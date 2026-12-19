import Foundation
import Observation

enum StudyError: Error, Equatable {
    /// A review got a 404 or a 409: the card is in the archive, or another device answered it first.
    case changed
    /// A review got a 429: too many AI requests.
    case tooManyRequests
    /// A review got a 503: the AI model gave no grade.
    case aiUnavailable
    case unexpected
}

/// The study queue of the signed-in learner in the group of the profile, and the card on screen.
@MainActor
@Observable
final class Study {
    private(set) var queue: [Components.Schemas.StudyCard]?
    /// The number of due cards of the last queue answer. It can be larger than the number of cards in `queue`.
    private(set) var due: Int?
    private(set) var nextDueAt: Date?
    /// The card on screen. A reload keeps it, so it can be absent from `queue`.
    private(set) var card: Components.Schemas.StudyCard?
    /// The feedback for `card`.
    private(set) var review: Components.Schemas.Review?
    /// True while a post-answer queue reload is in flight.
    var isRefreshing: Bool { activeRefreshes > 0 }

    private let api: any APIProtocol
    private let profile: Profile
    private let reminder: Reminder
    /// The group ID of the last queue call.
    private var groupId: String?
    /// The body of the last review that got no final answer.
    private var attempt: Components.Schemas.ReviewCreate?
    /// Invalidates pre-answer or superseded queue loads.
    private var loadGeneration = 0
    /// Tracks manual card advances (`next()`) so a matching post-answer load keeps the active next card.
    private var cardGeneration = 0
    /// Counts concurrent `refreshAfterAnswer()` calls driving `isRefreshing`.
    private var activeRefreshes = 0

    init(api: any APIProtocol, profile: Profile, reminder: Reminder) {
        self.api = api
        self.profile = profile
        self.reminder = reminder
    }

    func load() async throws {
        // After a move to another group the old queue does not show while the new group loads.
        if profile.me?.groupId != groupId {
            clear()
        }
        guard let groupId = profile.me?.groupId else {
            reminder.clear()
            return
        }
        self.groupId = groupId
        loadGeneration &+= 1
        let gen = loadGeneration
        let cardGen = cardGeneration
        let output = try await api.getStudyQueue(.init(path: .init(groupId: groupId)))
        // A later load, group change, or answered card superseded this response.
        guard self.groupId == groupId, loadGeneration == gen else { return }
        switch output {
        case let .ok(ok):
            let answer = try ok.body.json
            queue = answer.cards
            due = answer.due
            nextDueAt = answer.nextDueAt
            if card == nil {
                card = queue?.first
            } else if review == nil, let current = card {
                if let updated = answer.cards.first(where: { $0.card.id == current.card.id }) {
                    card = updated
                } else if cardGeneration == cardGen, answer.due == 0 {
                    card = nil
                }
            }
            await reminder.update(nextDueAt: answer.nextDueAt)
        case .forbidden:
            try await dropGroup()
        default:
            throw StudyError.unexpected
        }
    }

    /// Sends the answer to `card` without awaiting the background queue reload.
    func submitAnswer(_ text: String) async throws {
        guard let me = profile.me, let groupId = me.groupId, let card else { throw StudyError.unexpected }
        var body = Components.Schemas.ReviewCreate(
            attemptId: attempt?.attemptId ?? "", cardId: card.card.id, progressVersion: card.progressVersion, direction: me.direction,
            answer: text.trimmingCharacters(in: .whitespacesAndNewlines)
        )
        // The same card, progress version, direction and answer are a retry. A retry keeps the attempt ID, so the server counts the answer one time.
        if body != attempt {
            body.attemptId = UUID().uuidString
        }
        attempt = body
        let cardId = card.card.id
        let output = try await api.createReview(.init(path: .init(groupId: groupId), body: .json(body)))
        guard self.groupId == groupId, self.card?.card.id == cardId else { return }
        switch output {
        case let .created(created):
            review = try created.body.json
        case let .ok(ok):
            // The server counted this attempt before and gives the stored grade.
            review = try ok.body.json
        case .notFound, .conflict:
            // Another member archived the card, or another device of the learner answered it first.
            attempt = nil
            try? await load()
            guard self.groupId == groupId, self.card?.card.id == cardId else { throw StudyError.changed }
            next()
            throw StudyError.changed
        case .forbidden:
            attempt = nil
            try await dropGroup()
            return
        case .tooManyRequests:
            throw StudyError.tooManyRequests
        case .serviceUnavailable:
            throw StudyError.aiUnavailable
        default:
            throw StudyError.unexpected
        }
        attempt = nil
        loadGeneration &+= 1
    }

    /// Reloads the study queue after `submitAnswer(_:)` without failing the already-counted answer.
    func refreshAfterAnswer() async {
        activeRefreshes += 1
        defer { activeRefreshes -= 1 }
        // The server counted the answer, so an error of this load is no error of the answer.
        try? await load()
    }

    /// Shows the next card of the queue.
    func next() {
        cardGeneration &+= 1
        let answered = card?.card.id
        // After a failed reload the old queue still has the answered card.
        let before = queue?.count ?? 0
        queue?.removeAll { $0.card.id == answered }
        if let after = queue?.count, after < before, let currentDue = due {
            due = max(0, currentDue - (before - after))
        }
        review = nil
        card = queue?.first
    }

    /// The learner is not a member of the group. The profile loads again to get the current group ID.
    private func dropGroup() async throws {
        try await profile.load()
        clear()
    }

    private func clear() {
        loadGeneration &+= 1
        cardGeneration &+= 1
        groupId = nil
        queue = nil
        due = nil
        nextDueAt = nil
        card = nil
        review = nil
        attempt = nil
    }
}
