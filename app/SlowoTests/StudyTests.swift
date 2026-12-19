import Foundation
import Testing
import UserNotifications

@testable import Slowo

private extension Study {
    func answer(_ text: String) async throws {
        try await submitAnswer(text)
        if review != nil {
            await refreshAfterAnswer()
        }
    }
}

let cebula0 = Components.Schemas.StudyCard(card: cebula, progressVersion: 0, correct: 0, incorrect: 0)
let cebulaEdited: Components.Schemas.StudyCard = {
    var card = cebula
    card.pl = "Cebulka"
    return Components.Schemas.StudyCard(card: card, progressVersion: 1, correct: 0, incorrect: 0)
}()
let dom3 = Components.Schemas.StudyCard(card: dom, progressVersion: 3, correct: 2, incorrect: 1)
let psy0 = Components.Schemas.StudyCard(card: psy, progressVersion: 0, correct: 0, incorrect: 0)
let luk0 = Components.Schemas.StudyCard(card: luk, progressVersion: 0, correct: 0, incorrect: 0)
let later = start.addingTimeInterval(600)
let groupedPlRu = Components.Schemas.Me(id: "s1", email: "ola@example.com", displayName: "", direction: .plRu, reminder: false, groupId: "g1")

func q(_ cards: [Components.Schemas.StudyCard], due: Int? = nil, next: Date? = nil) -> Operations.GetStudyQueue.Output {
    .ok(.init(body: .json(.init(cards: cards, due: due ?? cards.count, nextDueAt: next))))
}

func graded(_ grade: Components.Schemas.Grade, _ correction: String) -> Components.Schemas.Review {
    .init(grade: grade, correction: correction)
}

struct StudyCase: Sendable, CustomTestStringConvertible {
    let name: String
    let answers: FakeAPI.Answers
    let action: @Sendable @MainActor (Study, Profile) async throws -> Void
    /// The calls after the `getMe` call of the first profile load.
    let calls: [String]
    let inputs: [String]
    let error: StudyError?
    let queue: [Components.Schemas.StudyCard]?
    /// The number of due cards of the last queue answer that loaded.
    let due: Int?
    let nextDueAt: Date?
    let card: Components.Schemas.StudyCard?
    let review: Components.Schemas.Review?

    var testDescription: String { name }
}

let studyCases: [StudyCase] = [
    StudyCase(
        name: "load reads the queue of the group",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], getStudyQueue: [q([cebula0, dom3], next: later)]),
        action: { study, _ in try await study.load() },
        calls: ["getStudyQueue"], inputs: ["getStudyQueue g1"], error: nil, queue: [cebula0, dom3], due: 2, nextDueAt: later, card: cebula0, review: nil
    ),
    StudyCase(
        name: "a load keeps the number of due cards",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], getStudyQueue: [q([cebula0, dom3], due: 12)]),
        action: { study, _ in try await study.load() },
        calls: ["getStudyQueue"], inputs: ["getStudyQueue g1"], error: nil, queue: [cebula0, dom3], due: 12, nextDueAt: nil, card: cebula0, review: nil
    ),
    StudyCase(
        name: "an empty queue keeps the next due time",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], getStudyQueue: [q([], next: later)]),
        action: { study, _ in try await study.load() },
        calls: ["getStudyQueue"], inputs: ["getStudyQueue g1"], error: nil, queue: [], due: 0, nextDueAt: later, card: nil, review: nil
    ),
    StudyCase(
        name: "a grammar card is in the queue",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], getStudyQueue: [q([psy0, cebula0])]),
        action: { study, _ in try await study.load() },
        calls: ["getStudyQueue"], inputs: ["getStudyQueue g1"], error: nil, queue: [psy0, cebula0], due: 2, nextDueAt: nil, card: psy0, review: nil
    ),
    StudyCase(
        name: "a reload keeps the card on screen",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], getStudyQueue: [q([cebula0, dom3]), q([dom3, luk0], next: later)]),
        action: { study, _ in
            try await study.load()
            try await study.load()
        },
        calls: ["getStudyQueue", "getStudyQueue"], inputs: ["getStudyQueue g1", "getStudyQueue g1"],
        error: nil, queue: [dom3, luk0], due: 2, nextDueAt: later, card: cebula0, review: nil
    ),
    StudyCase(
        name: "a reload refreshes the card on screen when it stays in the queue",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], getStudyQueue: [q([cebula0, dom3]), q([cebulaEdited, dom3])]),
        action: { study, _ in
            try await study.load()
            try await study.load()
        },
        calls: ["getStudyQueue", "getStudyQueue"], inputs: ["getStudyQueue g1", "getStudyQueue g1"],
        error: nil, queue: [cebulaEdited, dom3], due: 2, nextDueAt: nil, card: cebulaEdited, review: nil
    ),
    StudyCase(
        name: "a reload clears the card on screen when no due cards remain",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], getStudyQueue: [q([cebula0]), q([], due: 0, next: later)]),
        action: { study, _ in
            try await study.load()
            try await study.load()
        },
        calls: ["getStudyQueue", "getStudyQueue"], inputs: ["getStudyQueue g1", "getStudyQueue g1"],
        error: nil, queue: [], due: 0, nextDueAt: later, card: nil, review: nil
    ),
    StudyCase(
        name: "a failed reload keeps the queue",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([cebula0], next: later), .internalServerError(.init(body: .json(.init(message: "x"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.load()
        },
        calls: ["getStudyQueue", "getStudyQueue"], inputs: ["getStudyQueue g1", "getStudyQueue g1"],
        error: .unexpected, queue: [cebula0], due: 1, nextDueAt: later, card: cebula0, review: nil
    ),
    StudyCase(
        name: "a refused load loads the profile and clears the state",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            getStudyQueue: [q([cebula0], next: later), .forbidden(.init(body: .json(.init(message: "x"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.load()
        },
        calls: ["getStudyQueue", "getStudyQueue", "getMe"], inputs: ["getStudyQueue g1", "getStudyQueue g1"],
        error: nil, queue: nil, due: nil, nextDueAt: nil, card: nil, review: nil
    ),
    StudyCase(
        name: "a move to another group clears the state first",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(inG2)))],
            getStudyQueue: [q([cebula0], next: later), .internalServerError(.init(body: .json(.init(message: "x"))))]
        ),
        action: { study, profile in
            try await study.load()
            try await profile.load()
            try await study.load()
        },
        calls: ["getStudyQueue", "getMe", "getStudyQueue"], inputs: ["getStudyQueue g1", "getStudyQueue g2"],
        error: .unexpected, queue: nil, due: nil, nextDueAt: nil, card: nil, review: nil
    ),
    StudyCase(
        name: "a learner without a group sees no queue",
        answers: .init(getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))], getStudyQueue: [q([cebula0])]),
        action: { study, profile in
            try await study.load()
            try await profile.load()
            try await study.load()
        },
        calls: ["getStudyQueue", "getMe"], inputs: ["getStudyQueue g1"], error: nil, queue: nil, due: nil, nextDueAt: nil, card: nil, review: nil
    ),
    StudyCase(
        name: "a correct answer shows the feedback and loads the queue again",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), q([luk0], next: later)],
            createReview: [.created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer(" dom ")
        },
        calls: ["getStudyQueue", "createReview", "getStudyQueue"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom", "getStudyQueue g1"],
        error: nil, queue: [luk0], due: 1, nextDueAt: later, card: dom3, review: graded(.correct, "Dom")
    ),
    StudyCase(
        name: "show answer sends an empty answer",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), q([luk0])],
            createReview: [.created(.init(body: .json(graded(.again, "Dom"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("")
        },
        calls: ["getStudyQueue", "createReview", "getStudyQueue"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl -", "getStudyQueue g1"],
        error: nil, queue: [luk0], due: 1, nextDueAt: nil, card: dom3, review: graded(.again, "Dom")
    ),
    StudyCase(
        name: "a repeat of a counted answer shows the stored grade",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), q([luk0])],
            createReview: [.ok(.init(body: .json(graded(.almost, "Dom"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
        },
        calls: ["getStudyQueue", "createReview", "getStudyQueue"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom", "getStudyQueue g1"],
        error: nil, queue: [luk0], due: 1, nextDueAt: nil, card: dom3, review: graded(.almost, "Dom")
    ),
    StudyCase(
        name: "the answer goes in the direction of the profile",
        answers: .init(
            getMe: [.ok(.init(body: .json(groupedPlRu)))],
            getStudyQueue: [q([dom3, luk0]), q([luk0])],
            createReview: [.created(.init(body: .json(graded(.correct, "Дом"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("дом")
        },
        calls: ["getStudyQueue", "createReview", "getStudyQueue"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 pl-ru дом", "getStudyQueue g1"],
        error: nil, queue: [luk0], due: 1, nextDueAt: nil, card: dom3, review: graded(.correct, "Дом")
    ),
    StudyCase(
        name: "a failed reload after an answer keeps the old queue",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), .internalServerError(.init(body: .json(.init(message: "x"))))],
            createReview: [.created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
        },
        calls: ["getStudyQueue", "createReview", "getStudyQueue"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom", "getStudyQueue g1"],
        error: nil, queue: [dom3, luk0], due: 2, nextDueAt: nil, card: dom3, review: graded(.correct, "Dom")
    ),
    StudyCase(
        name: "a failed reload after the answer keeps the number",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0], due: 12), .internalServerError(.init(body: .json(.init(message: "x"))))],
            createReview: [.created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
        },
        calls: ["getStudyQueue", "createReview", "getStudyQueue"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom", "getStudyQueue g1"],
        error: nil, queue: [dom3, luk0], due: 12, nextDueAt: nil, card: dom3, review: graded(.correct, "Dom")
    ),
    StudyCase(
        name: "next shows the next card",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), q([luk0])],
            createReview: [.created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
            study.next()
        },
        calls: ["getStudyQueue", "createReview", "getStudyQueue"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom", "getStudyQueue g1"],
        error: nil, queue: [luk0], due: 1, nextDueAt: nil, card: luk0, review: nil
    ),
    StudyCase(
        name: "next after a failed reload skips the answered card",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), .internalServerError(.init(body: .json(.init(message: "x"))))],
            createReview: [.created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
            study.next()
        },
        calls: ["getStudyQueue", "createReview", "getStudyQueue"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom", "getStudyQueue g1"],
        error: nil, queue: [luk0], due: 1, nextDueAt: nil, card: luk0, review: nil
    ),
    StudyCase(
        name: "next after the last card shows the empty state",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3]), q([], next: later)],
            createReview: [.created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
            study.next()
        },
        calls: ["getStudyQueue", "createReview", "getStudyQueue"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom", "getStudyQueue g1"],
        error: nil, queue: [], due: 0, nextDueAt: later, card: nil, review: nil
    ),
    StudyCase(
        name: "a stale progress version shows the next card",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), q([cebula0, luk0])],
            createReview: [.conflict(.init(body: .json(.init(message: "x"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
        },
        calls: ["getStudyQueue", "createReview", "getStudyQueue"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom", "getStudyQueue g1"],
        error: .changed, queue: [cebula0, luk0], due: 2, nextDueAt: nil, card: cebula0, review: nil
    ),
    StudyCase(
        name: "an archived card shows the next card",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), q([cebula0, luk0])],
            createReview: [.notFound(.init(body: .json(.init(message: "x"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
        },
        calls: ["getStudyQueue", "createReview", "getStudyQueue"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom", "getStudyQueue g1"],
        error: .changed, queue: [cebula0, luk0], due: 2, nextDueAt: nil, card: cebula0, review: nil
    ),
    StudyCase(
        name: "a conflict with a failed reload shows the next card",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), .internalServerError(.init(body: .json(.init(message: "x"))))],
            createReview: [.conflict(.init(body: .json(.init(message: "x"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
        },
        calls: ["getStudyQueue", "createReview", "getStudyQueue"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom", "getStudyQueue g1"],
        error: .changed, queue: [luk0], due: 1, nextDueAt: nil, card: luk0, review: nil
    ),
    StudyCase(
        name: "a conflict on the last card shows a card of the new queue",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3]), q([cebula0], next: later)],
            createReview: [.conflict(.init(body: .json(.init(message: "x"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
        },
        calls: ["getStudyQueue", "createReview", "getStudyQueue"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom", "getStudyQueue g1"],
        error: .changed, queue: [cebula0], due: 1, nextDueAt: later, card: cebula0, review: nil
    ),
    StudyCase(
        name: "a rate-limited AI review keeps the card",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0])],
            createReview: [.tooManyRequests(.init(body: .json(.init(message: "too many AI requests"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
        },
        calls: ["getStudyQueue", "createReview"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom"],
        error: .tooManyRequests, queue: [dom3, luk0], due: 2, nextDueAt: nil, card: dom3, review: nil
    ),
    StudyCase(
        name: "an unavailable AI model keeps the card",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0])],
            createReview: [.serviceUnavailable(.init(body: .json(.init(message: "x"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
        },
        calls: ["getStudyQueue", "createReview"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom"],
        error: .aiUnavailable, queue: [dom3, luk0], due: 2, nextDueAt: nil, card: dom3, review: nil
    ),
    StudyCase(
        name: "a refused answer is an unexpected error",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0])],
            createReview: [.badRequest(.init(body: .json(.init(message: "x"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
        },
        calls: ["getStudyQueue", "createReview"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom"],
        error: .unexpected, queue: [dom3, luk0], due: 2, nextDueAt: nil, card: dom3, review: nil
    ),
    StudyCase(
        name: "a server error of a review keeps the card",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0])],
            createReview: [.internalServerError(.init(body: .json(.init(message: "x"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
        },
        calls: ["getStudyQueue", "createReview"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom"],
        error: .unexpected, queue: [dom3, luk0], due: 2, nextDueAt: nil, card: dom3, review: nil
    ),
    StudyCase(
        name: "a refused review loads the profile and clears the state",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            getStudyQueue: [q([dom3, luk0])],
            createReview: [.forbidden(.init(body: .json(.init(message: "x"))))]
        ),
        action: { study, _ in
            try await study.load()
            try await study.answer("dom")
        },
        calls: ["getStudyQueue", "createReview", "getMe"], inputs: ["getStudyQueue g1", "createReview g1 c2 3 ru-pl dom"],
        error: nil, queue: nil, due: nil, nextDueAt: nil, card: nil, review: nil
    ),
]

@MainActor
@Test(arguments: studyCases)
func study(_ c: StudyCase) async throws {
    let api = FakeAPI(c.answers)
    let profile = Profile(api: api)
    try await profile.load()
    let study = Study(api: api, profile: profile, reminder: Reminder(center: FakeNotifications(status: .notDetermined), profile: profile))

    var thrown: StudyError?
    do {
        try await c.action(study, profile)
    } catch let error as StudyError {
        thrown = error
    }

    #expect(thrown == c.error)
    #expect(api.calls == ["getMe"] + c.calls)
    #expect(api.inputs == c.inputs)
    #expect(study.queue == c.queue)
    #expect(study.due == c.due)
    #expect(study.nextDueAt == c.nextDueAt)
    #expect(study.card == c.card)
    #expect(study.review == c.review)
}

struct AttemptCase: Sendable, CustomTestStringConvertible {
    let name: String
    let answers: FakeAPI.Answers
    /// The steps after the first `load()`. Each step ignores its error.
    let action: @Sendable @MainActor (Study, Profile) async -> Void
    /// Whether the two reviews have the same attempt ID.
    let same: Bool

    var testDescription: String { name }
}

let attemptCases: [AttemptCase] = [
    AttemptCase(
        name: "a retry after a network error sends the same attempt",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], getStudyQueue: [q([dom3, luk0])]),
        action: { study, _ in
            try? await study.answer("dom")
            try? await study.answer("dom")
        },
        same: true
    ),
    AttemptCase(
        name: "a retry after an unavailable AI model sends the same attempt",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), q([luk0])],
            createReview: [.serviceUnavailable(.init(body: .json(.init(message: "x")))), .created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        action: { study, _ in
            try? await study.answer("dom")
            try? await study.answer("dom")
        },
        same: true
    ),
    AttemptCase(
        name: "a retry after a server error sends the same attempt",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), q([luk0])],
            createReview: [.internalServerError(.init(body: .json(.init(message: "x")))), .created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        action: { study, _ in
            try? await study.answer("dom")
            try? await study.answer("dom")
        },
        same: true
    ),
    AttemptCase(
        name: "a changed answer is a new attempt",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), q([luk0])],
            createReview: [.serviceUnavailable(.init(body: .json(.init(message: "x")))), .created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        action: { study, _ in
            try? await study.answer("dom")
            try? await study.answer("domek")
        },
        same: false
    ),
    AttemptCase(
        name: "a new direction is a new attempt",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            updateMe: [.ok(.init(body: .json(groupedPlRu)))],
            getStudyQueue: [q([dom3, luk0]), q([luk0])],
            createReview: [.serviceUnavailable(.init(body: .json(.init(message: "x")))), .created(.init(body: .json(graded(.correct, "Дом"))))]
        ),
        action: { study, profile in
            try? await study.answer("dom")
            try? await profile.update(.init(direction: .plRu))
            try? await study.answer("dom")
        },
        same: false
    ),
    AttemptCase(
        name: "the next card is a new attempt",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([cebula0, luk0]), q([luk0]), q([])],
            createReview: [.created(.init(body: .json(graded(.again, "Cebula")))), .created(.init(body: .json(graded(.again, "Łuk"))))]
        ),
        action: { study, _ in
            try? await study.answer("")
            study.next()
            try? await study.answer("")
        },
        same: false
    ),
]

@MainActor
@Test(arguments: attemptCases)
func attempt(_ c: AttemptCase) async throws {
    let api = FakeAPI(c.answers)
    let profile = Profile(api: api)
    try await profile.load()
    let study = Study(api: api, profile: profile, reminder: Reminder(center: FakeNotifications(status: .notDetermined), profile: profile))
    try await study.load()
    await c.action(study, profile)

    let reviews = api.reviews
    try #require(reviews.count == 2)
    #expect(UUID(uuidString: reviews[0].attemptId) != nil)
    #expect(UUID(uuidString: reviews[1].attemptId) != nil)
    #expect((reviews[0].attemptId == reviews[1].attemptId) == c.same)
}

struct StudyReminderCase: Sendable, CustomTestStringConvertible {
    let name: String
    let me: Components.Schemas.Me
    let getStudyQueue: [Operations.GetStudyQueue.Output]
    let calls: [String]

    var testDescription: String { name }
}

let studyReminderCases: [StudyReminderCase] = [
    StudyReminderCase(
        name: "a queue answer goes to the reminder",
        me: reminded, getStudyQueue: [q([cebula0], next: later)], calls: [scheduled]
    ),
    StudyReminderCase(
        name: "a failed load keeps the notification",
        me: reminded, getStudyQueue: [.internalServerError(.init(body: .json(.init(message: "x"))))], calls: []
    ),
    StudyReminderCase(
        name: "a load without a group removes the notification",
        me: alone, getStudyQueue: [], calls: [removed]
    ),
]

@MainActor
@Test(arguments: studyReminderCases)
func studyReminder(_ c: StudyReminderCase) async throws {
    let api = FakeAPI(.init(getMe: [.ok(.init(body: .json(c.me)))], getStudyQueue: c.getStudyQueue))
    let profile = Profile(api: api)
    try await profile.load()
    let center = FakeNotifications(status: .authorized)
    let study = Study(api: api, profile: profile, reminder: Reminder(center: center, profile: profile, now: { start }))
    try? await study.load()

    #expect(center.calls == c.calls)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func studySubmitAnswerReturnsImmediatelyWhileRefreshIsSuspended() async throws {
    let (entered, enteredCont) = AsyncStream<Void>.makeStream()
    let (release, releaseCont) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), q([luk0], next: later)],
            createReview: [.created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        holdGetStudyQueue: { call in
            guard call == 2 else { return }
            enteredCont.yield()
            for await _ in release {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let study = Study(api: api, profile: profile, reminder: Reminder(center: FakeNotifications(status: .notDetermined), profile: profile))

    try await study.load()
    try await study.submitAnswer("dom")

    #expect(study.review == graded(.correct, "Dom"))
    #expect(api.calls == ["getMe", "getStudyQueue", "createReview"])

    let refresh = Task { await study.refreshAfterAnswer() }
    for await _ in entered { break }

    // Even while getStudyQueue is suspended, review is already set for UI unlock.
    #expect(study.review == graded(.correct, "Dom"))

    releaseCont.finish()
    await refresh.value
    #expect(study.queue == [luk0])
    #expect(study.nextDueAt == later)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func nextDuringSuspendedRefreshOnFinalCardUpdatesNextDueAtAndReminder() async throws {
    let (entered, enteredCont) = AsyncStream<Void>.makeStream()
    let (release, releaseCont) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(reminded)))],
            getStudyQueue: [q([dom3]), q([], due: 0, next: later)],
            createReview: [.created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        holdGetStudyQueue: { call in
            guard call == 2 else { return }
            enteredCont.yield()
            for await _ in release {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let center = FakeNotifications(status: .authorized)
    let study = Study(api: api, profile: profile, reminder: Reminder(center: center, profile: profile, now: { start }))

    try await study.load()
    try await study.submitAnswer("dom")
    let refresh = Task { await study.refreshAfterAnswer() }
    for await _ in entered { break }

    study.next()
    #expect(study.card == nil)
    #expect(study.review == nil)
    #expect(study.due == 0)
    #expect(study.isRefreshing == true)

    releaseCont.finish()
    await refresh.value

    #expect(study.isRefreshing == false)
    #expect(study.card == nil)
    #expect(study.queue == [])
    #expect(study.due == 0)
    #expect(study.nextDueAt == later)
    #expect(center.calls == [removed, scheduled])
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func nextDuringSuspendedRefreshPreservesActiveNextCard() async throws {
    let (entered, enteredCont) = AsyncStream<Void>.makeStream()
    let (release, releaseCont) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(reminded)))],
            getStudyQueue: [q([dom3, luk0]), q([cebula0, luk0], due: 2, next: later)],
            createReview: [.created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        holdGetStudyQueue: { call in
            guard call == 2 else { return }
            enteredCont.yield()
            for await _ in release {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let center = FakeNotifications(status: .authorized)
    let study = Study(api: api, profile: profile, reminder: Reminder(center: center, profile: profile, now: { start }))

    try await study.load()
    try await study.submitAnswer("dom")
    let refresh = Task { await study.refreshAfterAnswer() }
    for await _ in entered { break }

    study.next()
    #expect(study.card == luk0)
    #expect(study.review == nil)

    releaseCont.finish()
    await refresh.value

    #expect(study.card == luk0)
    #expect(study.review == nil)
    #expect(study.queue == [cebula0, luk0])
    #expect(study.due == 2)
    #expect(study.nextDueAt == later)
    #expect(center.calls == [removed, scheduled])
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func stalePreAnswerLoadDoesNotOverwritePostAnswerReviewOrQueue() async throws {
    let (entered, enteredCont) = AsyncStream<Void>.makeStream()
    let (release, releaseCont) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            getStudyQueue: [q([dom3, luk0]), q([cebula0], due: 1, next: later)],
            createReview: [.created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        holdGetStudyQueue: { call in
            guard call == 2 else { return }
            enteredCont.yield()
            for await _ in release {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let study = Study(api: api, profile: profile, reminder: Reminder(center: FakeNotifications(status: .notDetermined), profile: profile))

    try await study.load()
    let staleLoad = Task { try? await study.load() }
    for await _ in entered { break }

    try await study.submitAnswer("dom")
    releaseCont.finish()
    await staleLoad.value

    #expect(study.card == dom3)
    #expect(study.review == graded(.correct, "Dom"))
    #expect(study.queue == [dom3, luk0])
    #expect(study.nextDueAt == nil)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func submitAnswerIgnoresResponseAfterGroupSwitch() async throws {
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (release, markRelease) = AsyncStream.makeStream(of: Void.self)
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(inG2)))],
            getStudyQueue: [q([dom3]), q([luk0])],
            createReview: [.created(.init(body: .json(graded(.correct, "Dom"))))]
        ),
        holdCreateReview: { _ in
            markEntered.yield()
            markEntered.finish()
            for await _ in release { break }
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let study = Study(api: api, profile: profile, reminder: Reminder(center: FakeNotifications(status: .notDetermined), profile: profile))

    try await study.load()
    let submit = Task { try await study.submitAnswer("dom") }
    for await _ in entered { break }

    try await profile.load()
    try await study.load()
    markRelease.yield()
    markRelease.finish()
    try await submit.value

    #expect(study.card == luk0)
    #expect(study.review == nil)
}
