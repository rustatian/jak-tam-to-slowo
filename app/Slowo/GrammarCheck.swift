import Foundation
import Observation

enum GrammarCheckError: Error, Equatable {
    /// The model refused to answer.
    case refused
    /// The model gave no cards that the server accepts.
    case invalid
    case unavailable
    /// The server returned 429: too many AI requests.
    case tooManyRequests
    /// The server refused the text of the request.
    case badText
}

/// A grammar check of a text for the group of the signed-in user, and the cards of the check before the save.
@MainActor
@Observable
final class GrammarCheck {
    private(set) var waiting = false
    /// True after a check that found no mistake, until the next request or `reset`.
    private(set) var clean = false
    /// The cards of the last check that are not saved and not removed. The check screen edits them.
    var cards: [GrammarFields] = []

    private let api: any APIProtocol
    private let profile: Profile
    private let collection: Cards
    private var requestGeneration = 0

    init(api: any APIProtocol, profile: Profile, collection: Cards) {
        self.api = api
        self.profile = profile
        self.collection = collection
    }

    /// Sends the text and keeps the generated grammar cards until saved or removed.
    func request(text: String) async throws {
        guard let groupId = profile.me?.groupId else { return }
        // The server accepts the text on one line.
        let text = trimmed(text.split(whereSeparator: \.isNewline).joined(separator: " "))
        requestGeneration &+= 1
        let gen = requestGeneration
        waiting = true
        clean = false
        defer {
            if requestGeneration == gen {
                waiting = false
            }
        }

        let output = try await api.createGrammarCheck(.init(path: .init(groupId: groupId), body: .json(.init(text: text))))
        guard profile.me?.groupId == groupId, requestGeneration == gen else { return }

        switch output {
        case let .ok(ok):
            let check = try ok.body.json
            cards = try check.cards.enumerated().map { position, card in
                guard let fields = GrammarFields(id: position, card) else { throw GrammarCheckError.invalid }
                return fields
            }
            clean = cards.isEmpty
        case .badRequest:
            throw GrammarCheckError.badText
        case .forbidden:
            // The user lost the AI consent or the group. The profile loads again to show the current state.
            try await profile.load()
            guard requestGeneration == gen else { return }
            if profile.me?.groupId != groupId {
                cards = []
            }
        case .tooManyRequests:
            throw GrammarCheckError.tooManyRequests
        case let .unprocessableContent(unprocessable):
            switch try unprocessable.body.json.error {
            case .refused:
                throw GrammarCheckError.refused
            case .invalid:
                throw GrammarCheckError.invalid
            }
        default:
            throw GrammarCheckError.unavailable
        }
    }

    /// Takes one card from the list.
    func remove(_ id: Int) {
        cards.removeAll { $0.id == id }
    }

    /// Creates the cards of the list one after the other, first card first. A created card leaves the list at once.
    /// Returns false when the user is not a member of the group any more. An error stops the save and keeps the cards that are left.
    @discardableResult
    func save() async throws -> Bool {
        let gen = requestGeneration
        var createdAny = false
        do {
            while let first = cards.first {
                // Without a result the user is not a member of the group any more, so no card can be saved.
                let saved = try await collection.create(first.create, reload: false)
                guard requestGeneration == gen else {
                    if createdAny || saved != nil {
                        await collection.reloadIfLoaded()
                    }
                    return false
                }
                guard saved != nil else {
                    cards = []
                    if createdAny {
                        await collection.reloadIfLoaded()
                    }
                    return false
                }
                createdAny = true
                remove(first.id)
            }
            if createdAny {
                await collection.reloadIfLoaded()
            }
            return true
        } catch {
            if createdAny {
                await collection.reloadIfLoaded()
            }
            throw error
        }
    }

    /// Removes the cards and the result of a check with no mistake.
    func reset() {
        requestGeneration &+= 1
        waiting = false
        cards = []
        clean = false
    }
}
