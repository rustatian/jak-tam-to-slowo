import Foundation
import Observation

enum DraftError: Error, Equatable {
    /// The model refused to answer.
    case refused
    /// The model gave no valid cards that the server accepts.
    case invalid
    case unavailable
    /// The server refused the text of the request.
    case badText
}

/// One drafted meaning waiting for review, editing, synonym merge, or batch save.
struct DraftItem: Identifiable, Hashable {
    let id: Int
    var fields: CardFields
}

/// AI drafts for all common meanings of a word or idiom, reviewed and saved in batch for the signed-in user's group.
@MainActor
@Observable
final class CardDraft {
    private(set) var waiting = false
    /// The drafted cards that have not been saved, merged, or removed.
    var cards: [DraftItem] = []

    private let api: any APIProtocol
    private let profile: Profile
    private let collection: Cards
    private var requestGeneration = 0

    init(api: any APIProtocol, profile: Profile, collection: Cards) {
        self.api = api
        self.profile = profile
        self.collection = collection
    }

    /// Requests AI drafts for all common meanings of `text` and stores them for review.
    func request(text: String, kind: Components.Schemas.DraftKind = .translation) async throws {
        guard let groupId = profile.me?.groupId else { return }
        requestGeneration &+= 1
        let gen = requestGeneration
        waiting = true
        defer {
            if requestGeneration == gen {
                waiting = false
            }
        }

        let body = Components.Schemas.DraftCreate(text: trimmed(text), kind: kind == .translation ? nil : kind)
        let output = try await api.createDraft(.init(path: .init(groupId: groupId), body: .json(body)))
        guard profile.me?.groupId == groupId, requestGeneration == gen else { return }

        switch output {
        case let .ok(ok):
            let draft = try ok.body.json
            guard !draft.cards.isEmpty else { throw DraftError.invalid }
            cards = draft.cards.enumerated().map { index, card in
                DraftItem(id: index, fields: CardFields(card))
            }
        case .badRequest:
            throw DraftError.badText
        case .forbidden:
            // The user lost the AI consent or the group. The profile loads again to show the current state.
            try await profile.load()
            guard requestGeneration == gen else { return }
            if profile.me?.groupId != groupId {
                cards = []
            }
        case let .unprocessableContent(unprocessable):
            switch try unprocessable.body.json.error {
            case .refused:
                throw DraftError.refused
            case .invalid:
                throw DraftError.invalid
            }
        default:
            throw DraftError.unavailable
        }
    }

    /// Removes one drafted meaning from the batch.
    func remove(_ id: Int) {
        cards.removeAll { $0.id == id }
    }

    /// Merges one drafted meaning as a synonym into an existing card and removes it from the batch.
    /// Returns nil when the user is no longer a member of the group.
    @discardableResult
    func merge(_ id: Int, into cardId: String, change: Components.Schemas.CardUpdate) async throws -> Components.Schemas.Card? {
        let gen = requestGeneration
        let updated = try await collection.update(cardId, change)
        guard requestGeneration == gen else { return updated }
        guard let updated else {
            cards = []
            return nil
        }
        remove(id)
        return updated
    }

    /// Saves all remaining drafted cards sequentially, removing each card immediately after creation.
    /// On error, unsaved cards stay in `cards`. On lost group membership, `cards` is cleared and created cards so far are returned.
    @discardableResult
    func saveAll() async throws -> [Components.Schemas.Card] {
        let gen = requestGeneration
        var created: [Components.Schemas.Card] = []
        while let first = cards.first {
            let saved = try await collection.create(first.fields.create)
            guard requestGeneration == gen else { return created }
            guard let saved else {
                cards = []
                return created
            }
            created.append(saved)
            remove(first.id)
        }
        return created
    }

    func reset() {
        requestGeneration &+= 1
        cards = []
        waiting = false
    }
}
