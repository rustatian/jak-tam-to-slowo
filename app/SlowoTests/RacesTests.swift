import Foundation
import Testing
import UserNotifications

@testable import Slowo

private extension Races {
    func answer(_ text: String) async throws {
        guard let raceId = current?.id else { throw RaceError.unexpected }
        try await submitAnswer(text)
        guard review != nil else { return }
        await refreshAfterAnswer(raceId: raceId)
    }
}

private let pOla0 = Components.Schemas.RaceParticipant(id: "p1", userId: "s1", displayName: "Ola", score: 0, joinedAt: start)
private let pOla1 = Components.Schemas.RaceParticipant(id: "p1", userId: "s1", displayName: "Ola", score: 1, joinedAt: start)
private let pOla2 = Components.Schemas.RaceParticipant(id: "p1", userId: "s1", displayName: "Ola", score: 2, joinedAt: start)
private let pAdam0 = Components.Schemas.RaceParticipant(id: "p2", userId: "s2", displayName: "Adam", score: 0, joinedAt: start.addingTimeInterval(60))
private let pAdam1 = Components.Schemas.RaceParticipant(id: "p2", userId: "s2", displayName: "Adam", score: 1, joinedAt: start.addingTimeInterval(60))
private let pAdam2 = Components.Schemas.RaceParticipant(id: "p2", userId: "s2", displayName: "Adam", score: 2, joinedAt: start.addingTimeInterval(60))

private let waitingRace = Components.Schemas.Race(
    id: "r1", direction: .ruPl, target: 2, status: .open, createdBy: "s1",
    createdAt: start, version: 0, participants: [pOla0]
)

private let activeRace = Components.Schemas.Race(
    id: "r1", direction: .ruPl, target: 2, status: .open, createdBy: "s1",
    createdAt: start, startedAt: start.addingTimeInterval(60), version: 0, participants: [pOla0, pAdam0]
)

private let otherOpenRace = Components.Schemas.Race(
    id: "r2", direction: .plRu, target: 5, status: .open, createdBy: "s2",
    createdAt: start, version: 0, participants: [pAdam0]
)

private let activePlRuRace = Components.Schemas.Race(
    id: "r3", direction: .plRu, target: 2, status: .open, createdBy: "s2",
    createdAt: start, startedAt: start.addingTimeInterval(60), version: 0, participants: [pAdam0, pOla0]
)

private let finishedRace = Components.Schemas.Race(
    id: "r1", direction: .ruPl, target: 2, status: .finished, createdBy: "s1", winnerId: "s1",
    createdAt: start, startedAt: start.addingTimeInterval(60), finishedAt: later, version: 2, participants: [pOla2, pAdam1]
)

private let finishedByAdam = Components.Schemas.Race(
    id: "r1", direction: .ruPl, target: 2, status: .finished, createdBy: "s1", winnerId: "s2",
    createdAt: start, startedAt: start.addingTimeInterval(60), finishedAt: later, version: 2, participants: [pAdam2, pOla0]
)

private let cancelledRace = Components.Schemas.Race(
    id: "r1", direction: .ruPl, target: 2, status: .cancelled, createdBy: "s1",
    createdAt: start, finishedAt: later, version: 1, participants: [pOla0]
)

private let pastRaceOld = Components.Schemas.Race(
    id: "r0", direction: .plRu, target: 10, status: .finished, createdBy: "s2", winnerId: "s2",
    createdAt: start.addingTimeInterval(-3600), startedAt: start.addingTimeInterval(-3500), finishedAt: start.addingTimeInterval(-3000),
    version: 10, participants: [pAdam2, pOla1]
)

private func pastPage(_ races: [Components.Schemas.Race], next: String? = nil) -> Operations.ListRaces.Output {
    .ok(.init(body: .json(.init(races: races, next: next))))
}

private func raceStudy(_ cards: [Components.Schemas.StudyCard], direction: Components.Schemas.Direction = .ruPl, total: Int? = nil) -> Operations.GetRaceStudyQueue.Output {
    .ok(.init(body: .json(.init(direction: direction, cards: cards, total: total ?? cards.count))))
}

private func raceReview(
    _ grade: Components.Schemas.Grade,
    _ correction: String,
    score: Components.Schemas.RaceScore? = nil
) -> Components.Schemas.Review {
    .init(grade: grade, correction: correction, race: score)
}

struct RacesCase: Sendable, CustomTestStringConvertible {
    let name: String
    let answers: FakeAPI.Answers
    let action: @Sendable @MainActor (Races, Profile) async throws -> Void
    let calls: [String]
    let inputs: [String]
    let error: RaceError?
    let loaded: Bool
    let current: Components.Schemas.Race?
    let past: [Components.Schemas.Race]
    let next: String?
    let endedRace: Components.Schemas.Race?

    var testDescription: String { name }
}

let racesCases: [RacesCase] = [
    RacesCase(
        name: "load reads the open race and past races",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listRaces: [pastPage([pastRaceOld], next: "cur1")],
            getCurrentRace: [.ok(.init(body: .json(activeRace)))]
        ),
        action: { races, _ in try await races.load() },
        calls: ["getCurrentRace", "listRaces"],
        inputs: ["getCurrentRace g1", "listRaces g1 limit=20"],
        error: nil, loaded: true, current: activeRace, past: [pastRaceOld], next: "cur1", endedRace: nil
    ),
    RacesCase(
        name: "load with no open race stores nil current and past list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listRaces: [pastPage([pastRaceOld])],
            getCurrentRace: [.noContent(.init())]
        ),
        action: { races, _ in try await races.load() },
        calls: ["getCurrentRace", "listRaces"],
        inputs: ["getCurrentRace g1", "listRaces g1 limit=20"],
        error: nil, loaded: true, current: nil, past: [pastRaceOld], next: nil, endedRace: nil
    ),
    RacesCase(
        name: "loadMorePast appends deduplicated page",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listRaces: [pastPage([finishedRace], next: "cur1"), pastPage([finishedRace, pastRaceOld])],
            getCurrentRace: [.noContent(.init())]
        ),
        action: { races, _ in
            try await races.load()
            try await races.loadMorePast()
        },
        calls: ["getCurrentRace", "listRaces", "listRaces"],
        inputs: ["getCurrentRace g1", "listRaces g1 limit=20", "listRaces g1 limit=20 after=cur1"],
        error: nil, loaded: true, current: nil, past: [finishedRace, pastRaceOld], next: nil, endedRace: nil
    ),
    RacesCase(
        name: "start creates an open race",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            startRace: [.created(.init(body: .json(waitingRace)))],
            listRaces: [pastPage([])],
            getCurrentRace: [.noContent(.init())]
        ),
        action: { races, _ in
            try await races.load()
            try await races.start(direction: .ruPl, target: 2)
        },
        calls: ["getCurrentRace", "listRaces", "startRace"],
        inputs: ["getCurrentRace g1", "listRaces g1 limit=20", "startRace g1 ru-pl 2"],
        error: nil, loaded: true, current: waitingRace, past: [], next: nil, endedRace: nil
    ),
    RacesCase(
        name: "start conflict reloads current race and throws alreadyOpen",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            startRace: [.conflict(.init(body: .json(.init(message: "open race exists"))))],
            listRaces: [pastPage([]), pastPage([])],
            getCurrentRace: [.noContent(.init()), .ok(.init(body: .json(otherOpenRace)))]
        ),
        action: { races, _ in
            try await races.load()
            try await races.start(direction: .ruPl, target: 10)
        },
        calls: ["getCurrentRace", "listRaces", "startRace", "getCurrentRace", "listRaces"],
        inputs: ["getCurrentRace g1", "listRaces g1 limit=20", "startRace g1 ru-pl 10", "getCurrentRace g1", "listRaces g1 limit=20"],
        error: .alreadyOpen, loaded: true, current: otherOpenRace, past: [], next: nil, endedRace: nil
    ),
    RacesCase(
        name: "start badRequest throws invalidTarget",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            startRace: [.badRequest(.init(body: .json(.init(message: "target"))))]
        ),
        action: { races, _ in try await races.start(direction: .ruPl, target: 0) },
        calls: ["startRace"],
        inputs: ["startRace g1 ru-pl 0"],
        error: .invalidTarget, loaded: false, current: nil, past: [], next: nil, endedRace: nil
    ),
    RacesCase(
        name: "join updates the current race",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listRaces: [pastPage([])],
            getCurrentRace: [.ok(.init(body: .json(otherOpenRace)))],
            joinRace: [.created(.init(body: .json(activePlRuRace)))]
        ),
        action: { races, _ in
            try await races.load()
            try await races.join()
        },
        calls: ["getCurrentRace", "listRaces", "joinRace"],
        inputs: ["getCurrentRace g1", "listRaces g1 limit=20", "joinRace g1 r2"],
        error: nil, loaded: true, current: activePlRuRace, past: [], next: nil, endedRace: nil
    ),
    RacesCase(
        name: "join conflict reloads and throws ended",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listRaces: [pastPage([]), pastPage([cancelledRace])],
            getCurrentRace: [.ok(.init(body: .json(otherOpenRace))), .noContent(.init())],
            joinRace: [.conflict(.init(body: .json(.init(message: "race is not open"))))]
        ),
        action: { races, _ in
            try await races.load()
            try await races.join()
        },
        calls: ["getCurrentRace", "listRaces", "joinRace", "getCurrentRace", "listRaces"],
        inputs: ["getCurrentRace g1", "listRaces g1 limit=20", "joinRace g1 r2", "getCurrentRace g1", "listRaces g1 limit=20"],
        error: .ended, loaded: true, current: nil, past: [cancelledRace], next: nil, endedRace: nil
    ),
    RacesCase(
        name: "cancel clears current race and refreshes past",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listRaces: [pastPage([]), pastPage([cancelledRace])],
            getCurrentRace: [.ok(.init(body: .json(waitingRace)))],
            cancelRace: [.noContent(.init())]
        ),
        action: { races, _ in
            try await races.load()
            try await races.cancel()
        },
        calls: ["getCurrentRace", "listRaces", "cancelRace", "listRaces"],
        inputs: ["getCurrentRace g1", "listRaces g1 limit=20", "cancelRace g1 r1", "listRaces g1 limit=20"],
        error: nil, loaded: true, current: nil, past: [cancelledRace], next: nil, endedRace: nil
    ),
    RacesCase(
        name: "cancel forbidden while still in group throws notParticipant",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(grouped)))],
            listRaces: [pastPage([]), pastPage([])],
            getCurrentRace: [.ok(.init(body: .json(otherOpenRace))), .ok(.init(body: .json(otherOpenRace)))],
            cancelRace: [.forbidden(.init(body: .json(.init(message: "not a participant"))))]
        ),
        action: { races, _ in
            try await races.load()
            try await races.cancel()
        },
        calls: ["getCurrentRace", "listRaces", "cancelRace", "getMe", "getCurrentRace", "listRaces"],
        inputs: ["getCurrentRace g1", "listRaces g1 limit=20", "cancelRace g1 r2", "getCurrentRace g1", "listRaces g1 limit=20"],
        error: .notParticipant, loaded: true, current: otherOpenRace, past: [], next: nil, endedRace: nil
    ),
    RacesCase(
        name: "cancel forbidden after removal from group clears state",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            listRaces: [pastPage([])],
            getCurrentRace: [.ok(.init(body: .json(waitingRace)))],
            cancelRace: [.forbidden(.init(body: .json(.init(message: "forbidden"))))]
        ),
        action: { races, _ in
            try await races.load()
            try await races.cancel()
        },
        calls: ["getCurrentRace", "listRaces", "cancelRace", "getMe"],
        inputs: ["getCurrentRace g1", "listRaces g1 limit=20", "cancelRace g1 r1"],
        error: nil, loaded: false, current: nil, past: [], next: nil, endedRace: nil
    ),
    RacesCase(
        name: "poll detects finished race and sets endedRace",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listRaces: [pastPage([]), pastPage([finishedByAdam])],
            getCurrentRace: [.ok(.init(body: .json(activeRace))), .noContent(.init())]
        ),
        action: { races, _ in
            try await races.load()
            await races.poll()
        },
        calls: ["getCurrentRace", "listRaces", "getCurrentRace", "listRaces"],
        inputs: ["getCurrentRace g1", "listRaces g1 limit=20", "getCurrentRace g1", "listRaces g1 limit=20"],
        error: nil, loaded: true, current: nil, past: [finishedByAdam], next: nil, endedRace: finishedByAdam
    ),
    RacesCase(
        name: "poll does nothing before initial load succeeds",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))]
        ),
        action: { races, _ in
            await races.poll()
        },
        calls: [],
        inputs: [],
        error: nil, loaded: false, current: nil, past: [], next: nil, endedRace: nil
    ),
    RacesCase(
        name: "poll ignores transient server errors",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listRaces: [pastPage([])],
            getCurrentRace: [.ok(.init(body: .json(activeRace))), .internalServerError(.init(body: .json(.init(message: "x"))))]
        ),
        action: { races, _ in
            try await races.load()
            await races.poll()
        },
        calls: ["getCurrentRace", "listRaces", "getCurrentRace"],
        inputs: ["getCurrentRace g1", "listRaces g1 limit=20", "getCurrentRace g1"],
        error: nil, loaded: true, current: activeRace, past: [], next: nil, endedRace: nil
    ),
    RacesCase(
        name: "moving to another group clears old race state",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(inG2)))],
            listRaces: [pastPage([pastRaceOld]), pastPage([])],
            getCurrentRace: [.ok(.init(body: .json(activeRace))), .internalServerError(.init(body: .json(.init(message: "x"))))]
        ),
        action: { races, profile in
            try await races.load()
            try await profile.load()
            try await races.load()
        },
        calls: ["getCurrentRace", "listRaces", "getMe", "getCurrentRace", "listRaces"],
        inputs: ["getCurrentRace g1", "listRaces g1 limit=20", "getCurrentRace g2", "listRaces g2 limit=20"],
        error: .unexpected, loaded: false, current: nil, past: [], next: nil, endedRace: nil
    ),
]

@MainActor
@Test(arguments: racesCases)
func racesLifecycle(_ c: RacesCase) async throws {
    let api = FakeAPI(c.answers)
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let reminder = Reminder(center: notifications, profile: profile)
    let races = Races(api: api, profile: profile, reminder: reminder, notifications: notifications)

    var thrown: RaceError?
    do {
        try await c.action(races, profile)
    } catch let error as RaceError {
        thrown = error
    }

    #expect(thrown == c.error)
    #expect(Array(api.calls.dropFirst()).sorted() == c.calls.sorted())
    #expect(api.inputs.sorted() == c.inputs.sorted())
    #expect(races.loaded == c.loaded)
    #expect(races.current == c.current)
    #expect(races.past == c.past)
    #expect(races.next == c.next)
    #expect(races.endedRace == c.endedRace)
}

@MainActor
@Test
func raceStudyAndScoring() async throws {
    let score1 = Components.Schemas.RaceScore(raceId: "r3", delta: 1, scoreAfter: 1, version: 1, status: .open)
    let api = FakeAPI(.init(
        // Profile direction is ru-pl, while the race direction is pl-ru.
        getMe: [.ok(.init(body: .json(grouped)))],
        createReview: [.created(.init(body: .json(raceReview(.correct, "Лук", score: score1))))],
        listRaces: [pastPage([])],
        getCurrentRace: [.ok(.init(body: .json(activePlRuRace))), .ok(.init(body: .json(activePlRuRace)))],
        getRaceStudyQueue: [raceStudy([cebula0, dom3], direction: .plRu, total: 2), raceStudy([dom3, cebula0], direction: .plRu, total: 2)]
    ))
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()
    try await races.loadStudy()
    #expect(races.card == cebula0)
    #expect(races.total == 2)

    try await races.answer("  Лук  ")
    #expect(api.reviews.count == 1)
    #expect(api.reviews[0].raceId == "r3")
    #expect(api.reviews[0].direction == .plRu)
    #expect(api.reviews[0].answer == "Лук")
    #expect(races.review?.race == score1)

    races.nextCard()
    #expect(races.review == nil)
    #expect(races.card == dom3)
}

@MainActor
@Test
func raceAnswerWinningSetsEndedRace() async throws {
    let winScore = Components.Schemas.RaceScore(raceId: "r1", delta: 1, scoreAfter: 2, version: 2, status: .finished, winnerId: "s1")
    let api = FakeAPI(.init(
        getMe: [.ok(.init(body: .json(grouped)))],
        createReview: [.created(.init(body: .json(raceReview(.correct, "Cebula", score: winScore))))],
        listRaces: [pastPage([]), pastPage([finishedRace])],
        getCurrentRace: [.ok(.init(body: .json(activeRace)))],
        getRaceStudyQueue: [raceStudy([cebula0], direction: .ruPl, total: 1)]
    ))
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()
    try await races.loadStudy()
    try await races.answer("Cebula")

    #expect(races.current == nil)
    #expect(races.endedRace == finishedRace)
    #expect(races.past == [finishedRace])
}

@MainActor
@Test
func raceAnswerRetryReusesAttemptIdAfter503() async throws {
    let score1 = Components.Schemas.RaceScore(raceId: "r1", delta: 1, scoreAfter: 1, version: 1, status: .open)
    let api = FakeAPI(.init(
        getMe: [.ok(.init(body: .json(grouped)))],
        createReview: [
            .serviceUnavailable(.init(body: .json(.init(message: "ai")))),
            .created(.init(body: .json(raceReview(.correct, "Cebula", score: score1)))),
        ],
        listRaces: [pastPage([])],
        getCurrentRace: [.ok(.init(body: .json(activeRace))), .ok(.init(body: .json(activeRace)))],
        getRaceStudyQueue: [raceStudy([cebula0]), raceStudy([cebula0])]
    ))
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()
    try await races.loadStudy()

    var thrown: RaceError?
    do {
        try await races.answer("Cebula")
    } catch let error as RaceError {
        thrown = error
    }
    #expect(thrown == .aiUnavailable)

    try await races.answer("Cebula")
    #expect(api.reviews.count == 2)
    #expect(api.reviews[0].attemptId == api.reviews[1].attemptId)
    #expect(api.reviews[0].raceId == "r1")
}

@MainActor
@Test
func raceAnswerReturnsTooManyRequestsOn429() async throws {
    let api = FakeAPI(.init(
        getMe: [.ok(.init(body: .json(grouped)))],
        createReview: [.tooManyRequests(.init(body: .json(.init(message: "too many AI requests"))))],
        listRaces: [pastPage([])],
        getCurrentRace: [.ok(.init(body: .json(activeRace)))],
        getRaceStudyQueue: [raceStudy([cebula0])]
    ))
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()
    try await races.loadStudy()

    var thrown: RaceError?
    do {
        try await races.answer("Cebula")
    } catch let error as RaceError {
        thrown = error
    }
    #expect(thrown == .tooManyRequests)
    #expect(races.card == cebula0)
}

@MainActor
@Test
func raceNotificationsRequestedOnceWhenNotDetermined() async throws {
    let api = FakeAPI(.init(getMe: [.ok(.init(body: .json(grouped)))]))
    let profile = Profile(api: api)
    try await profile.load()

    let notDetermined = FakeNotifications(status: .notDetermined, grant: true)
    let reminder = Reminder(center: notDetermined, profile: profile)
    let races = Races(api: api, profile: profile, reminder: reminder, notifications: notDetermined)

    await races.requestNotificationsIfNeeded()
    await races.requestNotificationsIfNeeded()
    #expect(notDetermined.calls == ["request", removed])
    #expect(reminder.allowed == true)

    let alreadyDenied = FakeNotifications(status: .denied)
    let racesDenied = Races(api: api, profile: profile, reminder: Reminder(center: alreadyDenied, profile: profile), notifications: alreadyDenied)
    await racesDenied.requestNotificationsIfNeeded()
    #expect(alreadyDenied.calls.isEmpty)
}

@Test(arguments: [
    ErrorMessageCase(name: "invalid target", error: RaceError.invalidTarget, message: "Cel musi wynosić od 1 do 100 punktów."),
    ErrorMessageCase(name: "already open race", error: RaceError.alreadyOpen, message: "W grupie trwają już inne zawody."),
    ErrorMessageCase(name: "ended race", error: RaceError.ended, message: "Te zawody zostały już zakończone."),
    ErrorMessageCase(name: "not participant", error: RaceError.notParticipant, message: "Nie uczestniczysz w tych zawodach."),
    ErrorMessageCase(name: "changed race card", error: RaceError.changed, message: "Fiszka lub wynik się zmieniły."),
    ErrorMessageCase(name: "unavailable AI for race review", error: RaceError.aiUnavailable, message: "Model AI jest teraz niedostępny. Spróbuj ponownie."),
    ErrorMessageCase(name: "rate-limited AI for race review", error: RaceError.tooManyRequests, message: "Zbyt wiele prób. Spróbuj ponownie później."),
    ErrorMessageCase(name: "unexpected race error", error: RaceError.unexpected, message: "Coś poszło nie tak. Spróbuj ponownie."),
])
func raceErrorMessage(_ c: ErrorMessageCase) {
    #expect(errorMessage(c.error) == c.message)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func racesSubmitAnswerReturnsImmediatelyWhileRefreshIsSuspended() async throws {
    let score1 = Components.Schemas.RaceScore(raceId: "r1", delta: 1, scoreAfter: 1, version: 1, status: .open)
    let (entered, enteredCont) = AsyncStream<Void>.makeStream()
    let (release, releaseCont) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createReview: [.created(.init(body: .json(raceReview(.correct, "Cebula", score: score1))))],
            listRaces: [pastPage([])],
            getCurrentRace: [.ok(.init(body: .json(activeRace))), .ok(.init(body: .json(activeRace)))],
            getRaceStudyQueue: [raceStudy([cebula0, dom3]), raceStudy([dom3, cebula0])]
        ),
        holdGetRaceStudyQueue: { call in
            guard call == 2 else { return }
            enteredCont.yield()
            for await _ in release {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()
    try await races.loadStudy()
    try await races.submitAnswer("Cebula")

    #expect(races.review?.race == score1)
    #expect(races.current?.participants.first(where: { $0.userId == "s1" })?.score == 1)
    #expect(api.calls.filter { $0 == "getRaceStudyQueue" }.count == 1)

    let refresh = Task { await races.refreshAfterAnswer(raceId: "r1") }
    for await _ in entered { break }

    #expect(races.review?.race == score1)

    releaseCont.finish()
    await refresh.value
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func winningSubmitAnswerSetsEndedRaceFallbackBeforeRefreshPast() async throws {
    let winScore = Components.Schemas.RaceScore(raceId: "r1", delta: 1, scoreAfter: 2, version: 2, status: .finished, winnerId: "s1")
    let (entered, enteredCont) = AsyncStream<Void>.makeStream()
    let (release, releaseCont) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createReview: [.created(.init(body: .json(raceReview(.correct, "Cebula", score: winScore))))],
            listRaces: [pastPage([]), pastPage([finishedRace])],
            getCurrentRace: [.ok(.init(body: .json(activeRace)))],
            getRaceStudyQueue: [raceStudy([cebula0])]
        ),
        holdListRaces: { call in
            guard call == 2 else { return }
            enteredCont.yield()
            for await _ in release {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()
    try await races.loadStudy()
    try await races.submitAnswer("Cebula")

    // Fallback endedRace is populated immediately so RaceEndedView never flashes empty state.
    #expect(races.current == nil)
    #expect(races.endedRace?.id == "r1")
    #expect(races.endedRace?.status == .finished)
    #expect(races.endedRace?.winnerId == "s1")
    #expect(races.endedRace?.participants.first(where: { $0.userId == "s1" })?.score == 2)

    let refresh = Task { await races.refreshAfterAnswer(raceId: "r1") }
    for await _ in entered { break }
    #expect(races.endedRace != nil)

    releaseCont.finish()
    await refresh.value
    #expect(races.endedRace == finishedRace)
    #expect(races.past == [finishedRace])
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func nextCardDuringSuspendedLoadStudyPreservesNextCard() async throws {
    let (entered, enteredCont) = AsyncStream<Void>.makeStream()
    let (release, releaseCont) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listRaces: [pastPage([])],
            getCurrentRace: [.ok(.init(body: .json(activeRace)))],
            getRaceStudyQueue: [raceStudy([cebula0, dom3]), raceStudy([luk0, dom3])]
        ),
        holdGetRaceStudyQueue: { call in
            guard call == 2 else { return }
            enteredCont.yield()
            for await _ in release {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()
    try await races.loadStudy()
    let reload = Task { try? await races.loadStudy() }
    for await _ in entered { break }

    races.nextCard()
    #expect(races.card == dom3)
    #expect(races.review == nil)

    releaseCont.finish()
    await reload.value

    #expect(races.card == dom3)
    #expect(races.review == nil)
    #expect(races.queue == [luk0, dom3])
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func stalePollDoesNotClobberNewerMutation() async throws {
    let (entered, enteredCont) = AsyncStream<Void>.makeStream()
    let (release, releaseCont) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            startRace: [.created(.init(body: .json(otherOpenRace)))],
            listRaces: [pastPage([]), pastPage([cancelledRace])],
            getCurrentRace: [.ok(.init(body: .json(activeRace))), .noContent(.init())],
            cancelRace: [.noContent(.init())]
        ),
        holdGetCurrentRace: { call in
            guard call == 2 else { return }
            enteredCont.yield()
            for await _ in release {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()
    let stalePoll = Task { await races.poll() }
    for await _ in entered { break }

    try await races.cancel()
    try await races.start(direction: .plRu, target: 5)
    #expect(races.current == otherOpenRace)
    #expect(races.endedRace == nil)

    releaseCont.finish()
    await stalePoll.value

    #expect(races.current == otherOpenRace)
    #expect(races.endedRace == nil)
    #expect(races.past == [cancelledRace])
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func racesLoadRunsCurrentAndPastConcurrently() async throws {
    let barrier = ConcurrencyBarrier()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listRaces: [pastPage([pastRaceOld])],
            getCurrentRace: [.ok(.init(body: .json(activeRace)))]
        ),
        holdGetCurrentRace: { _ in await barrier.arrive() },
        holdListRaces: { _ in await barrier.arrive() }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()

    #expect(races.current == activeRace)
    #expect(races.past == [pastRaceOld])
    #expect(Set(api.calls) == ["getMe", "getCurrentRace", "listRaces"])
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func refreshAfterAnswerRunsStudyQueueAndCurrentRaceConcurrently() async throws {
    let barrier = ConcurrencyBarrier()
    let score1 = Components.Schemas.RaceScore(raceId: "r1", delta: 1, scoreAfter: 1, version: 1, status: .open)
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createReview: [.created(.init(body: .json(raceReview(.correct, "Cebula", score: score1))))],
            listRaces: [pastPage([])],
            getCurrentRace: [.ok(.init(body: .json(activeRace))), .ok(.init(body: .json(activeRace)))],
            getRaceStudyQueue: [raceStudy([cebula0, dom3]), raceStudy([dom3])]
        ),
        holdGetCurrentRace: { call in
            if call == 2 { await barrier.arrive() }
        },
        holdGetRaceStudyQueue: { call in
            if call == 2 { await barrier.arrive() }
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()
    try await races.loadStudy()
    try await races.submitAnswer("Cebula")
    await races.refreshAfterAnswer(raceId: "r1")

    #expect(races.queue == [dom3])
    #expect(races.current == activeRace)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func pollWhenOpponentEndsRaceDoesNotClearCurrentBeforeEndedRaceIsReady() async throws {
    let (entered, enteredCont) = AsyncStream<Void>.makeStream()
    let (release, releaseCont) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listRaces: [pastPage([]), pastPage([finishedByAdam])],
            getCurrentRace: [.ok(.init(body: .json(activeRace))), .noContent(.init())],
            getRaceStudyQueue: [raceStudy([cebula0])]
        ),
        holdListRaces: { call in
            guard call == 2 else { return }
            enteredCont.yield()
            for await _ in release {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()
    try await races.loadStudy()

    let pollTask = Task { await races.poll() }
    for await _ in entered { break }

    // While refreshPast is in flight, current and endedRace must not both be nil (that flashes the empty ended state).
    #expect((races.current == nil && races.endedRace == nil) == false)

    releaseCont.finish()
    await pollTask.value
    #expect(races.current == nil)
    #expect(races.endedRace == finishedByAdam)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func pollWhenOpponentEndsAndStartsNewRaceStillSetsEndedRace() async throws {
    let (entered, enteredCont) = AsyncStream<Void>.makeStream()
    let (release, releaseCont) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listRaces: [pastPage([]), pastPage([finishedByAdam])],
            getCurrentRace: [.ok(.init(body: .json(activeRace))), .ok(.init(body: .json(otherOpenRace)))],
            getRaceStudyQueue: [
                raceStudy([cebula0]),
                .forbidden(.init(body: .json(.init(message: "not a participant of this race")))),
            ]
        ),
        holdListRaces: { call in
            guard call == 2 else { return }
            enteredCont.yield()
            for await _ in release {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()
    try await races.loadStudy()

    let pollTask = Task { await races.poll() }
    for await _ in entered { break }

    // Simulates RaceStudyView `.task(id: races.current?.id)` calling `loadStudy()` if `current` changes before `refreshPast` finishes.
    if races.current?.id == otherOpenRace.id {
        try? await races.loadStudy()
    }

    releaseCont.finish()
    await pollTask.value
    #expect(races.endedRace == finishedByAdam)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func dismissingEndedRaceWhileRefreshPastInFlightUpdatesPastWithoutReopeningBanner() async throws {
    let winScore = Components.Schemas.RaceScore(raceId: "r1", delta: 1, scoreAfter: 2, version: 2, status: .finished, winnerId: "s1")
    let (entered, enteredCont) = AsyncStream<Void>.makeStream()
    let (release, releaseCont) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createReview: [.created(.init(body: .json(raceReview(.correct, "Cebula", score: winScore))))],
            listRaces: [pastPage([]), pastPage([finishedRace])],
            getCurrentRace: [.ok(.init(body: .json(activeRace)))],
            getRaceStudyQueue: [raceStudy([cebula0])]
        ),
        holdListRaces: { call in
            guard call == 2 else { return }
            enteredCont.yield()
            for await _ in release {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()
    try await races.loadStudy()
    try await races.submitAnswer("Cebula")

    let refresh = Task { await races.refreshAfterAnswer(raceId: "r1") }
    for await _ in entered { break }

    races.clearEndedRace()
    #expect(races.endedRace == nil)

    releaseCont.finish()
    await refresh.value

    #expect(races.endedRace == nil)
    #expect(races.past == [finishedRace])
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func raceSubmitAnswerIgnoresResponseAfterGroupSwitch() async throws {
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (release, markRelease) = AsyncStream.makeStream(of: Void.self)
    let score1 = Components.Schemas.RaceScore(raceId: "r1", delta: 1, scoreAfter: 1, version: 1, status: .open)
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(inG2)))],
            createReview: [.created(.init(body: .json(raceReview(.correct, "Cebula", score: score1))))],
            listRaces: [pastPage([]), pastPage([])],
            getCurrentRace: [.ok(.init(body: .json(activeRace))), .noContent(.init())],
            getRaceStudyQueue: [raceStudy([cebula0])]
        ),
        holdCreateReview: { _ in
            markEntered.yield()
            markEntered.finish()
            for await _ in release { break }
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .authorized)
    let races = Races(api: api, profile: profile, reminder: Reminder(center: notifications, profile: profile), notifications: notifications)

    try await races.load()
    try await races.loadStudy()
    let submit = Task { try await races.submitAnswer("Cebula") }
    for await _ in entered { break }

    try await profile.load()
    try await races.load()
    markRelease.yield()
    markRelease.finish()
    try await submit.value

    #expect(races.current == nil)
    #expect(races.review == nil)
}
