import Foundation
import Observation

enum CardError: Error, Equatable {
    /// The server refused a text of the card.
    case rejected
    /// The card is in the archive.
    case gone
    case unexpected
}

/// The loaded pages of the cards of the group of the signed-in user for a search text, as the server has them.
@MainActor
@Observable
final class Cards {
    private static let pageSize = 50

    private(set) var cards: [Components.Schemas.Card]?
    /// The after value of the next page of `cards`. It is nil when no page follows or when `cards` is nil.
    private(set) var next: String?
    /// The trimmed search text of the answer in `cards`. It is empty when `cards` is nil.
    private(set) var query = ""
    /// The card kind filter of the answer in `cards`. It is nil when all kinds were requested.
    private(set) var kinds: [Components.Schemas.CardKind]?

    private let api: any APIProtocol
    private let profile: Profile
    /// The group ID, trimmed search text, and card kind filter of the last call.
    private var last: (groupId: String, query: String, kinds: [Components.Schemas.CardKind]?)?
    private var loadGeneration = 0

    init(api: any APIProtocol, profile: Profile) {
        self.api = api
        self.profile = profile
    }

    func load(query: String, kinds: [Components.Schemas.CardKind]? = nil) async throws {
        // After a move to another group or a switch of collection, old cards do not show while the new list loads.
        if profile.me?.groupId != last?.groupId || kinds != last?.kinds {
            clear()
        }
        guard let groupId = profile.me?.groupId else { return }
        let query = query.trimmingCharacters(in: .whitespacesAndNewlines)
        loadGeneration &+= 1
        let gen = loadGeneration
        last = (groupId, query, kinds)
        // A reload keeps the length of the list, and a new search text or kind filter starts with one page.
        let limit = (query == self.query && kinds == self.kinds) ? max(Self.pageSize, cards?.count ?? 0) : Self.pageSize
        let output = try await api.listCards(.init(path: .init(groupId: groupId), query: .init(q: query.isEmpty ? nil : query, kind: kinds, limit: limit)))
        // A later call superseded this response, so this answer is old.
        guard loadGeneration == gen, last?.groupId == groupId, last?.query == query, last?.kinds == kinds else { return }
        switch output {
        case let .ok(ok):
            let page = try ok.body.json
            cards = page.cards
            next = page.next
            self.query = query
            self.kinds = kinds
        case .forbidden:
            try await dropGroup()
        default:
            throw CardError.unexpected
        }
    }

    /// Adds the next page to `cards`.
    func loadMore() async throws {
        guard let after = next, let groupId = last?.groupId else { return }
        let gen = loadGeneration
        let query = self.query
        let kinds = self.kinds
        let output = try await api.listCards(.init(path: .init(groupId: groupId), query: .init(q: query.isEmpty ? nil : query, kind: kinds, limit: Self.pageSize, after: after)))
        // Another call changed the generation, group, `next`, search text, or kind filter while this call ran.
        guard loadGeneration == gen, last?.groupId == groupId, next == after, self.query == query, self.kinds == kinds else { return }
        switch output {
        case let .ok(ok):
            let page = try ok.body.json
            // Another member can change a card between two pages, so a card of the list can come again.
            let shown = Set(cards?.map(\.id) ?? [])
            cards?.append(contentsOf: page.cards.filter { !shown.contains($0.id) })
            next = page.next
        case .forbidden:
            try await dropGroup()
        default:
            throw CardError.unexpected
        }
    }

    /// The first 5 cards of `kind` for a search text. A 200 or a thrown error keeps `cards`, `next`, `query`, `kinds` and `last`, so the list does not change and an answer of a running `load` stays valid.
    func similar(to text: String, kind: Components.Schemas.CardKind = .translation) async throws -> [Components.Schemas.Card] {
        guard let groupId = profile.me?.groupId else { return [] }
        let text = text.trimmingCharacters(in: .whitespacesAndNewlines)
        switch try await api.listCards(.init(path: .init(groupId: groupId), query: .init(q: text, kind: [kind], limit: 5))) {
        case let .ok(ok):
            return try Array(ok.body.json.cards.filter { $0.kind == kind }.prefix(5))
        case .forbidden:
            try await dropGroup()
            return []
        default:
            throw CardError.unexpected
        }
    }

    /// Existing cards of the same kind matching one search term.
    func synonymMatches(for query: String, kind: Components.Schemas.CardKind) async throws -> [Components.Schemas.Card] {
        guard let groupId = profile.me?.groupId else { return [] }
        let query = trimmed(query)
        guard !query.isEmpty else { return [] }
        switch try await api.listCards(
            .init(path: .init(groupId: groupId), query: .init(q: query, kind: [kind], limit: Self.pageSize))
        ) {
        case let .ok(ok):
            return try ok.body.json.cards.filter { $0.kind == kind }
        case .forbidden:
            if profile.me?.groupId == groupId {
                try await dropGroup()
            }
            return []
        default:
            throw CardError.unexpected
        }
    }

    /// Existing cards of the same kind matching Polish or Russian terms (including alternatives).
    func synonymCandidates(pl: String, ru: String, kind: Components.Schemas.CardKind) async throws -> [Components.Schemas.Card] {
        guard let groupId = profile.me?.groupId else { return [] }
        let queries = [trimmed(pl), trimmed(ru)].reduce(into: [String]()) { list, q in
            guard !q.isEmpty, !list.contains(where: { searchKey($0) == searchKey(q) }) else { return }
            list.append(q)
        }
        guard !queries.isEmpty else { return [] }
        let api = self.api
        let outputs = try await withThrowingTaskGroup(of: (Int, Operations.ListCards.Output).self) { group in
            for (index, q) in queries.enumerated() {
                group.addTask {
                    let output = try await api.listCards(
                        .init(path: .init(groupId: groupId), query: .init(q: q, kind: [kind], limit: Self.pageSize))
                    )
                    return (index, output)
                }
            }
            var ordered = Array<Operations.ListCards.Output?>(repeating: nil, count: queries.count)
            for try await (index, output) in group {
                ordered[index] = output
            }
            return ordered.compactMap { $0 }
        }
        var seen = Set<String>()
        var candidates: [Components.Schemas.Card] = []
        for output in outputs {
            switch output {
            case let .ok(ok):
                for card in try ok.body.json.cards where card.kind == kind && seen.insert(card.id).inserted {
                    candidates.append(card)
                }
            case .forbidden:
                if profile.me?.groupId == groupId {
                    try await dropGroup()
                }
                return []
            default:
                throw CardError.unexpected
            }
        }
        return candidates
    }

    @discardableResult
    func update(_ id: String, _ change: Components.Schemas.CardUpdate) async throws -> Components.Schemas.Card? {
        guard let groupId = profile.me?.groupId else { throw CardError.unexpected }
        switch try await api.updateCard(.init(path: .init(groupId: groupId, cardId: id), body: .json(change))) {
        case let .ok(ok):
            let updated = try ok.body.json
            // The edit is stored, so a failed reload does not report an error of the edit.
            try? await load(query: query, kinds: kinds)
            return updated
        case .badRequest:
            throw CardError.rejected
        case .notFound:
            // Another member archived the card, so its row goes away.
            try? await load(query: query, kinds: kinds)
            throw CardError.gone
        case .conflict:
            try? await load(query: query, kinds: kinds)
            throw CardError.unexpected
        case .forbidden:
            try await dropGroup()
            return nil
        default:
            throw CardError.unexpected
        }
    }

    /// The result is the new card. It is nil when the user is not a member of the group.
    func create(_ card: Components.Schemas.CardCreate, reload: Bool = true) async throws -> Components.Schemas.Card? {
        guard let groupId = profile.me?.groupId else { throw CardError.unexpected }
        switch try await api.createCard(.init(path: .init(groupId: groupId), body: .json(card))) {
        case let .created(created):
            // The card is stored. An error of this load makes the learner save again, and a second save makes a second card.
            if reload {
                await reloadIfLoaded()
            }
            return try created.body.json
        case .badRequest:
            throw CardError.rejected
        case .forbidden:
            try await dropGroup()
            return nil
        default:
            throw CardError.unexpected
        }
    }

    /// Reloads the current list once when the collection tab has already loaded cards.
    func reloadIfLoaded() async {
        if cards != nil {
            try? await load(query: query, kinds: kinds)
        }
    }

    /// Archives a card. A card that is in the archive already is not an error.
    func archive(_ id: String) async throws {
        guard let groupId = profile.me?.groupId else { throw CardError.unexpected }
        switch try await api.archiveCard(.init(path: .init(groupId: groupId, cardId: id))) {
        case .noContent, .notFound:
            // The card is archived, so a failed reload does not report an error of the archive.
            try? await load(query: query, kinds: kinds)
        case .forbidden:
            try await dropGroup()
        default:
            throw CardError.unexpected
        }
    }

    /// The user is not a member of the group. The profile loads again to get the current group ID.
    private func dropGroup() async throws {
        try await profile.load()
        clear()
    }

    private func clear() {
        loadGeneration &+= 1
        cards = nil
        next = nil
        query = ""
        kinds = nil
    }
}
