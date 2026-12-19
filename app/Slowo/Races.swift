import Foundation
import Observation
import UserNotifications

enum RaceError: Error, Equatable {
    /// The server rejected the target score.
    case invalidTarget
    /// Another member already started an open race in this group.
    case alreadyOpen
    /// The race already finished or was cancelled.
    case ended
    /// The signed-in member is not a participant of this race.
    case notParticipant
    /// A race review got a 404 or a 409: the card is in the archive, or another device answered it first.
    case changed
    /// A race review got a 429: too many AI requests.
    case tooManyRequests
    /// A race review got a 503: the AI model gave no grade.
    case aiUnavailable
    case unexpected
}

/// The open race, past races, and race training state of the signed-in learner in the group of the profile.
@MainActor
@Observable
final class Races {
    private static let pageSize = 20

    private(set) var loaded = false
    private(set) var current: Components.Schemas.Race?
    private(set) var past: [Components.Schemas.Race] = []
    /// The after value of the next page of `past`. It is nil when no page follows.
    private(set) var next: String?
    /// The race that finished or was cancelled while the learner was viewing or training in it.
    private(set) var endedRace: Components.Schemas.Race?

    /// The loaded batch of cards for training in `current`.
    private(set) var queue: [Components.Schemas.StudyCard]?
    /// The number of non-archived translation cards in the group.
    private(set) var total: Int?
    /// The card on screen during race training. A reload keeps it while it stays active.
    private(set) var card: Components.Schemas.StudyCard?
    /// The feedback for `card`.
    private(set) var review: Components.Schemas.Review?

    private let api: any APIProtocol
    private let profile: Profile
    private let reminder: Reminder
    private let notifications: any Notifications
    private let onNotificationsAuthorized: (@MainActor () async -> Void)?
    /// The group ID of the last load.
    private var groupId: String?
    /// The race ID that owns `queue`, `card`, and `review`.
    private var trainingRaceId: String?
    /// The body of the last race review that got no final answer.
    private var attempt: Components.Schemas.ReviewCreate?
    /// Ensures the tab asks for notification permission at most once per run.
    private var askedNotifications = false
    /// Invalidates stale poll or reload responses after mutations.
    private var stateGeneration = 0
    /// Tracks `nextCard()` and `clearTraining()` so concurrent `loadStudy()` preserves an active next card.
    private var cardGeneration = 0

    init(
        api: any APIProtocol,
        profile: Profile,
        reminder: Reminder,
        notifications: any Notifications,
        onNotificationsAuthorized: (@MainActor () async -> Void)? = nil
    ) {
        self.api = api
        self.profile = profile
        self.reminder = reminder
        self.notifications = notifications
        self.onNotificationsAuthorized = onNotificationsAuthorized
    }

    /// Asks for notification permission on the first open of the Zawody tab when iOS has not asked yet.
    func requestNotificationsIfNeeded() async {
        guard !askedNotifications else { return }
        let status = await notifications.authorizationStatus()
        guard !Task.isCancelled else { return }
        askedNotifications = true
        if status == .notDetermined {
            _ = try? await notifications.requestAuthorization(options: [.alert, .sound])
            guard !Task.isCancelled else { return }
            await reminder.refresh()
        }
        guard !Task.isCancelled else { return }
        await onNotificationsAuthorized?()
    }

    /// Loads the open race and the first page of past races for the current group.
    func load() async throws {
        if profile.me?.groupId != groupId {
            clear()
        }
        guard let groupId = profile.me?.groupId else { return }
        self.groupId = groupId
        stateGeneration &+= 1
        let gen = stateGeneration
        let limit = max(Self.pageSize, past.count)
        async let currentTask = fetchCurrent(groupId)
        async let pastTask = fetchPast(groupId, limit: limit, after: nil)
        let (fetchedCurrent, fetchedPast) = try await (currentTask, pastTask)
        guard self.groupId == groupId, stateGeneration == gen else { return }
        switch (fetchedCurrent, fetchedPast) {
        case (.forbidden, _), (_, .forbidden):
            try await dropGroup()
        case let (.race(race), .page(page)):
            current = race
            past = page.races
            next = page.next
            loaded = true
            if let trainingRaceId, current?.id != trainingRaceId {
                clearTraining()
            }
        }
    }

    /// Refreshes the open race silently while the race screen is open.
    func poll() async {
        guard loaded, let groupId = profile.me?.groupId, self.groupId == groupId else { return }
        let gen = stateGeneration
        let previousId = current?.id
        do {
            let fetched = try await fetchCurrent(groupId)
            guard self.groupId == groupId, stateGeneration == gen else { return }
            switch fetched {
            case .forbidden:
                try await dropGroup()
            case let .race(race):
                if let previousId, race?.id != previousId {
                    let wasTrainingPrevious = trainingRaceId == previousId
                    try? await refreshPast(groupId)
                    guard self.groupId == groupId, stateGeneration == gen else { return }
                    stateGeneration &+= 1
                    current = race
                    loaded = true
                    if (race == nil || wasTrainingPrevious),
                       let finished = past.first(where: { $0.id == previousId }) {
                        endedRace = finished
                    }
                } else {
                    current = race
                    loaded = true
                }
            }
        } catch {
            // Polling runs repeatedly in the background of the screen; transient errors do not interrupt the user.
        }
    }

    /// Adds the next page of past races to `past`.
    func loadMorePast() async throws {
        guard let after = next, let groupId, profile.me?.groupId == groupId else { return }
        let gen = stateGeneration
        let fetched = try await fetchPast(groupId, limit: Self.pageSize, after: after)
        guard self.groupId == groupId, stateGeneration == gen, next == after else { return }
        switch fetched {
        case .forbidden:
            try await dropGroup()
        case let .page(page):
            let shown = Set(past.map(\.id))
            past.append(contentsOf: page.races.filter { !shown.contains($0.id) })
            next = page.next
        }
    }

    /// Starts a new open race in the current group.
    func start(direction: Components.Schemas.Direction, target: Int) async throws {
        guard let groupId = profile.me?.groupId else { throw RaceError.unexpected }
        self.groupId = groupId
        stateGeneration &+= 1
        let gen = stateGeneration
        let output = try await api.startRace(.init(path: .init(groupId: groupId), body: .json(.init(direction: direction, target: target))))
        guard self.groupId == groupId, stateGeneration == gen else { return }
        switch output {
        case let .created(created):
            stateGeneration &+= 1
            current = try created.body.json
            loaded = true
            endedRace = nil
            clearTraining()
        case .badRequest:
            throw RaceError.invalidTarget
        case .conflict:
            try? await load()
            throw RaceError.alreadyOpen
        case .forbidden:
            try await dropGroup()
        default:
            throw RaceError.unexpected
        }
    }

    /// Joins the open race of the current group.
    func join() async throws {
        guard let groupId = profile.me?.groupId, let raceId = current?.id else { throw RaceError.unexpected }
        stateGeneration &+= 1
        let gen = stateGeneration
        let output = try await api.joinRace(.init(path: .init(groupId: groupId, raceId: raceId)))
        guard self.groupId == groupId, stateGeneration == gen else { return }
        switch output {
        case let .ok(ok):
            stateGeneration &+= 1
            current = try ok.body.json
            endedRace = nil
        case let .created(created):
            stateGeneration &+= 1
            current = try created.body.json
            endedRace = nil
        case .notFound, .conflict:
            try? await load()
            throw RaceError.ended
        case .forbidden:
            try await dropGroup()
        default:
            throw RaceError.unexpected
        }
    }

    /// Cancels the open race of the current group.
    func cancel() async throws {
        guard let groupId = profile.me?.groupId, let raceId = current?.id else { throw RaceError.unexpected }
        stateGeneration &+= 1
        let gen = stateGeneration
        let output = try await api.cancelRace(.init(path: .init(groupId: groupId, raceId: raceId)))
        guard self.groupId == groupId, stateGeneration == gen else { return }
        switch output {
        case .noContent:
            stateGeneration &+= 1
            current = nil
            endedRace = nil
            clearTraining()
            try? await refreshPast(groupId)
        case .notFound, .conflict:
            try? await load()
            throw RaceError.ended
        case .forbidden:
            try await handleForbidden(groupId)
        default:
            throw RaceError.unexpected
        }
    }

    /// Loads up to 10 translation cards for training in the open race.
    func loadStudy() async throws {
        guard let groupId = profile.me?.groupId, let race = current else { return }
        if trainingRaceId != race.id {
            clearTraining()
            trainingRaceId = race.id
        }
        let stateGen = stateGeneration
        let cardGen = cardGeneration
        let output = try await api.getRaceStudyQueue(.init(path: .init(groupId: groupId, raceId: race.id)))
        guard self.groupId == groupId, stateGeneration == stateGen, trainingRaceId == race.id else { return }
        switch output {
        case let .ok(ok):
            guard current?.id == race.id else { return }
            let answer = try ok.body.json
            queue = answer.cards
            total = answer.total
            if card == nil {
                card = queue?.first
            } else if review == nil, let currentCard = card {
                if let updated = answer.cards.first(where: { $0.card.id == currentCard.card.id }) {
                    card = updated
                } else if cardGeneration == cardGen, answer.total == 0 {
                    card = nil
                }
            }
        case .notFound, .conflict:
            await syncEndedRace(race.id, groupId: groupId)
            throw RaceError.ended
        case .forbidden:
            try await handleForbidden(groupId)
        default:
            throw RaceError.unexpected
        }
    }

    /// Sends an answer for the card on screen inside the open race without awaiting background refreshes.
    func submitAnswer(_ text: String) async throws {
        guard let me = profile.me, let groupId = me.groupId, let race = current, let card else {
            throw RaceError.unexpected
        }
        var body = Components.Schemas.ReviewCreate(
            attemptId: attempt?.attemptId ?? "",
            cardId: card.card.id,
            progressVersion: card.progressVersion,
            direction: race.direction,
            answer: text.trimmingCharacters(in: .whitespacesAndNewlines),
            raceId: race.id
        )
        // The same card, progress version, direction, answer and race are a retry and keep the attempt ID.
        if body != attempt {
            body.attemptId = UUID().uuidString
        }
        attempt = body
        let cardId = card.card.id
        let output = try await api.createReview(.init(path: .init(groupId: groupId), body: .json(body)))
        guard self.groupId == groupId, current?.id == race.id, self.card?.card.id == cardId else { return }
        let scored: Components.Schemas.Review
        switch output {
        case let .created(created):
            scored = try created.body.json
        case let .ok(ok):
            scored = try ok.body.json
        case .notFound, .conflict:
            attempt = nil
            stateGeneration &+= 1
            if current?.id != race.id {
                throw RaceError.ended
            }
            try? await loadStudy()
            guard self.groupId == groupId else { throw RaceError.changed }
            if current?.id != race.id {
                throw RaceError.ended
            }
            nextCard()
            throw RaceError.changed
        case .forbidden:
            attempt = nil
            try await handleForbidden(groupId)
            return
        case .tooManyRequests:
            throw RaceError.tooManyRequests
        case .serviceUnavailable:
            throw RaceError.aiUnavailable
        default:
            throw RaceError.unexpected
        }
        attempt = nil
        stateGeneration &+= 1
        review = scored
        if let raceScore = scored.race {
            applyScore(raceScore, userId: me.id)
            if raceScore.status == .finished {
                if current?.id == race.id {
                    endedRace = current
                }
                current = nil
            }
        }
    }

    /// Refreshes race training queue and open race state concurrently after `submitAnswer(_:)`.
    func refreshAfterAnswer(raceId: String) async {
        guard let groupId = profile.me?.groupId, self.groupId == groupId else { return }
        if endedRace?.id == raceId {
            let gen = stateGeneration
            try? await refreshPast(groupId)
            guard self.groupId == groupId, stateGeneration == gen, endedRace?.id == raceId else { return }
            if let finished = past.first(where: { $0.id == raceId }) {
                endedRace = finished
            }
        } else if current?.id == raceId {
            async let studyRefresh: Void = {
                try? await loadStudy()
            }()
            async let pollRefresh: Void = poll()
            _ = await (studyRefresh, pollRefresh)
        }
    }

    /// Advances to the next card of the race training queue.
    func nextCard() {
        cardGeneration &+= 1
        let answered = card?.card.id
        queue?.removeAll { $0.card.id == answered }
        review = nil
        card = queue?.first
    }

    /// Dismisses the ended-race summary banner.
    func clearEndedRace() {
        endedRace = nil
        clearTraining()
    }

    private enum CurrentFetch: Sendable {
        case race(Components.Schemas.Race?)
        case forbidden
    }

    private enum PastFetch: Sendable {
        case page(Components.Schemas.Races)
        case forbidden
    }

    private func fetchCurrent(_ groupId: String) async throws -> CurrentFetch {
        switch try await api.getCurrentRace(.init(path: .init(groupId: groupId))) {
        case let .ok(ok):
            return .race(try ok.body.json)
        case .noContent:
            return .race(nil)
        case .forbidden:
            return .forbidden
        default:
            throw RaceError.unexpected
        }
    }

    private func fetchPast(_ groupId: String, limit: Int, after: String?) async throws -> PastFetch {
        switch try await api.listRaces(.init(path: .init(groupId: groupId), query: .init(limit: limit, after: after))) {
        case let .ok(ok):
            return .page(try ok.body.json)
        case .forbidden:
            return .forbidden
        default:
            throw RaceError.unexpected
        }
    }

    private func refreshPast(_ groupId: String) async throws {
        let gen = stateGeneration
        let limit = max(Self.pageSize, past.count)
        let fetched = try await fetchPast(groupId, limit: limit, after: nil)
        guard self.groupId == groupId, stateGeneration == gen else { return }
        switch fetched {
        case .forbidden:
            try await dropGroup()
        case let .page(page):
            past = page.races
            next = page.next
        }
    }

    private func applyScore(_ score: Components.Schemas.RaceScore, userId: String) {
        guard var race = current, race.id == score.raceId else { return }
        race.version = max(race.version, score.version)
        race.status = score.status
        if let winnerId = score.winnerId {
            race.winnerId = winnerId
        }
        if let index = race.participants.firstIndex(where: { $0.userId == userId }) {
            race.participants[index].score = score.scoreAfter
        }
        race.participants.sort { lhs, rhs in
            if lhs.score != rhs.score { return lhs.score > rhs.score }
            if lhs.joinedAt != rhs.joinedAt { return lhs.joinedAt < rhs.joinedAt }
            return lhs.id < rhs.id
        }
        current = race
    }

    private func syncEndedRace(_ raceId: String, groupId: String) async {
        stateGeneration &+= 1
        let gen = stateGeneration
        if current?.id == raceId {
            endedRace = current
        }
        current = nil
        try? await refreshPast(groupId)
        guard self.groupId == groupId, stateGeneration == gen, endedRace?.id == raceId else { return }
        if let finished = past.first(where: { $0.id == raceId }) {
            endedRace = finished
        }
    }

    /// Distinguishes removal from the group from not being a participant of the race.
    private func handleForbidden(_ groupId: String) async throws {
        stateGeneration &+= 1
        let gen = stateGeneration
        try await profile.load()
        guard stateGeneration == gen else { return }
        if profile.me?.groupId != groupId {
            clear()
            return
        }
        try? await load()
        throw RaceError.notParticipant
    }

    /// The learner is not a member of the group. The profile loads again to get the current group ID.
    private func dropGroup() async throws {
        try await profile.load()
        clear()
    }

    private func clearTraining() {
        cardGeneration &+= 1
        queue = nil
        total = nil
        card = nil
        review = nil
        trainingRaceId = nil
        attempt = nil
    }

    private func clear() {
        stateGeneration &+= 1
        loaded = false
        current = nil
        past = []
        next = nil
        endedRace = nil
        groupId = nil
        clearTraining()
    }
}

extension Components.Schemas.Race {
    var isWaiting: Bool { status == .open && startedAt == nil }

    func isParticipant(_ userId: String?) -> Bool {
        guard let userId else { return false }
        return participants.contains { $0.userId == userId }
    }

    var directionBadge: String {
        switch direction {
        case .ruPl: "RU → PL"
        case .plRu: "PL → RU"
        }
    }

    var directionLabel: String {
        switch direction {
        case .ruPl: "Z rosyjskiego na polski"
        case .plRu: "Z polskiego na rosyjski"
        }
    }

    func winnerDisplayName(meId: String?) -> String? {
        guard let winnerId else { return nil }
        if winnerId == meId { return "Ty" }
        if let participant = participants.first(where: { $0.userId == winnerId }) {
            return participant.label
        }
        return "Usunięte konto"
    }
}

extension Components.Schemas.RaceParticipant {
    var label: String {
        displayName.isEmpty ? "Bez nazwy" : displayName
    }
}
