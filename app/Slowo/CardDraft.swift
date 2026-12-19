import Foundation
import Observation

enum DraftError: Error, Equatable {
    /// The model refused to answer.
    case refused
    /// The model gave no valid cards that the server accepts.
    case invalid
    case unavailable
    /// The server returned 429: too many AI requests.
    case tooManyRequests
    /// The server refused the text of the request.
    case badText
}

enum DraftSaveResult: Equatable {
    case saved([Components.Schemas.Card])
    case superseded
}

enum DraftMergeResult: Equatable {
    case merged(Components.Schemas.Card)
    case lostMembership
    case superseded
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
    private(set) var saving = false
    /// The drafted cards that have not been saved, merged, or removed.
    var cards: [DraftItem] = []

    private let api: any APIProtocol
    private let profile: Profile
    private let collection: Cards
    private var batchGroupId: String?
    private var requestGeneration = 0

    init(api: any APIProtocol, profile: Profile, collection: Cards) {
        self.api = api
        self.profile = profile
        self.collection = collection
    }

    /// Requests AI drafts for all common meanings of `text` and stores them for review.
    func request(text: String, kind: Components.Schemas.DraftKind = .translation) async throws {
        guard !saving, let groupId = profile.me?.groupId else { return }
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
            batchGroupId = groupId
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
                clearBatch()
            }
        case .tooManyRequests:
            throw DraftError.tooManyRequests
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
        guard !saving else { return }
        cards.removeAll { $0.id == id }
        if cards.isEmpty {
            batchGroupId = nil
        }
    }

    /// Merges one drafted meaning as a synonym into an existing card and removes it from the batch.
    @discardableResult
    func merge(_ id: Int, into cardId: String, change: Components.Schemas.CardUpdate) async throws -> DraftMergeResult {
        guard !saving else { return .superseded }
        guard let groupId = batchGroupId, profile.me?.groupId == groupId else {
            clearBatch()
            return .superseded
        }
        let gen = requestGeneration
        saving = true
        defer {
            if requestGeneration == gen {
                saving = false
            }
        }
        let updated = try await collection.update(cardId, change)
        guard requestGeneration == gen else { return .superseded }
        guard let updated else {
            clearBatch()
            return .lostMembership
        }
        cards.removeAll { $0.id == id }
        if cards.isEmpty {
            batchGroupId = nil
        }
        return .merged(updated)
    }

    /// Saves all remaining drafted cards sequentially, removing each card immediately after creation and reloading once.
    /// On error, unsaved cards stay in `cards`. On lost group membership, `cards` is cleared and created cards so far are returned.
    @discardableResult
    func saveAll() async throws -> DraftSaveResult {
        guard !saving else { return .superseded }
        guard let groupId = batchGroupId, profile.me?.groupId == groupId else {
            clearBatch()
            return .superseded
        }
        let gen = requestGeneration
        saving = true
        defer {
            if requestGeneration == gen {
                saving = false
            }
        }
        var created: [Components.Schemas.Card] = []
        do {
            while let first = cards.first {
                guard profile.me?.groupId == groupId, requestGeneration == gen else {
                    if !created.isEmpty {
                        await collection.reloadIfLoaded()
                    }
                    if profile.me?.groupId != groupId, requestGeneration == gen {
                        clearBatch()
                    }
                    return .superseded
                }
                let saved = try await collection.create(first.fields.create, reload: false)
                guard requestGeneration == gen else {
                    if !created.isEmpty || saved != nil {
                        await collection.reloadIfLoaded()
                    }
                    return .superseded
                }
                guard let saved else {
                    clearBatch()
                    if !created.isEmpty {
                        await collection.reloadIfLoaded()
                    }
                    return .saved(created)
                }
                created.append(saved)
                cards.removeAll { $0.id == first.id }
            }
            if !created.isEmpty {
                await collection.reloadIfLoaded()
            }
            batchGroupId = nil
            return .saved(created)
        } catch {
            if !created.isEmpty {
                await collection.reloadIfLoaded()
            }
            throw error
        }
    }

    func reset() {
        requestGeneration &+= 1
        clearBatch()
        waiting = false
        saving = false
    }

    private func clearBatch() {
        cards = []
        batchGroupId = nil
    }
}
