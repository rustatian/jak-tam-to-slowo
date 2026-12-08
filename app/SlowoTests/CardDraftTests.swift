import Foundation
import Testing

@testable import Slowo

let doneCard = Components.Schemas.Draft(card: domDraft)
let idiomDraft = Components.Schemas.CardCreate(
    pl: "Prosto z mostu", ru: "Прямо, без обиняков", examplePl: "Powiedział mi prosto z mostu.", exampleRu: "Он сказал мне прямо.",
    meaningRu: "откровенно", alternativesPl: ["Bez ogródek"], alternativesRu: ["Откровенно"], kind: .idiom
)
let doneIdiom = Components.Schemas.Draft(card: idiomDraft)
let doneChoices = Components.Schemas.Draft(choices: ["овощ", "оружие"])

func okDraft(_ draft: Components.Schemas.Draft) -> Operations.CreateDraft.Output {
    .ok(.init(body: .json(draft)))
}

struct DraftCase: Sendable, CustomTestStringConvertible {
    let name: String
    let answers: FakeAPI.Answers
    let action: @Sendable @MainActor (CardDraft) async throws -> Void
    let calls: [String]
    let inputs: [String]
    let error: DraftError?
    let step: CardDraft.Step

    var testDescription: String { name }
}

let draftCases: [DraftCase] = [
    DraftCase(
        name: "a draft with one meaning becomes a card",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], createDraft: [okDraft(doneCard)]),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"],
        inputs: ["createDraft g1 лук -"],
        error: nil, step: .card(CardFields(domDraft))
    ),
    DraftCase(
        name: "an idiom draft sends kind idiom and keeps the idiom kind",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], createDraft: [okDraft(doneIdiom)]),
        action: { try await $0.request(text: "prosto z mostu", kind: .idiom) },
        calls: ["getMe", "createDraft"],
        inputs: ["createDraft g1 prosto z mostu - kind=idiom"],
        error: nil, step: .card(CardFields(idiomDraft))
    ),
    DraftCase(
        name: "the text of a request is trimmed",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], createDraft: [okDraft(doneCard)]),
        action: { try await $0.request(text: " лук \n") },
        calls: ["getMe", "createDraft"],
        inputs: ["createDraft g1 лук -"],
        error: nil, step: .card(CardFields(domDraft))
    ),
    DraftCase(
        name: "a word with more meanings gives the meanings",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], createDraft: [okDraft(doneChoices)]),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"],
        inputs: ["createDraft g1 лук -"],
        error: nil, step: .choices(["овощ", "оружие"])
    ),
    DraftCase(
        name: "a request with a meaning sends the text and the meaning",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))], createDraft: [okDraft(doneChoices), okDraft(doneCard)]
        ),
        action: { draft in
            try await draft.request(text: " лук ")
            try await draft.request(text: " лук ", meaning: "оружие")
        },
        calls: ["getMe", "createDraft", "createDraft"],
        inputs: ["createDraft g1 лук -", "createDraft g1 лук оружие"],
        error: nil, step: .card(CardFields(domDraft))
    ),
    DraftCase(
        name: "a failed request with a meaning keeps the meanings",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createDraft: [okDraft(doneChoices), .serviceUnavailable(.init(body: .json(.init(message: "ai unavailable"))))]
        ),
        action: { draft in
            try await draft.request(text: "лук")
            try await draft.request(text: "лук", meaning: "оружие")
        },
        calls: ["getMe", "createDraft", "createDraft"],
        inputs: ["createDraft g1 лук -", "createDraft g1 лук оружие"],
        error: .unavailable, step: .choices(["овощ", "оружие"])
    ),
    DraftCase(
        name: "a refused draft",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createDraft: [.unprocessableContent(.init(body: .json(.init(error: .refused, message: "refused"))))]
        ),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"], inputs: ["createDraft g1 лук -"], error: .refused, step: .idle
    ),
    DraftCase(
        name: "an invalid draft",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createDraft: [.unprocessableContent(.init(body: .json(.init(error: .invalid, message: "invalid"))))]
        ),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"], inputs: ["createDraft g1 лук -"], error: .invalid, step: .idle
    ),
    DraftCase(
        name: "an unavailable model",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createDraft: [.serviceUnavailable(.init(body: .json(.init(message: "ai unavailable"))))]
        ),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"], inputs: ["createDraft g1 лук -"], error: .unavailable, step: .idle
    ),
    DraftCase(
        name: "a 200 draft with no card and no meanings",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], createDraft: [okDraft(.init())]),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"], inputs: ["createDraft g1 лук -"], error: .invalid, step: .idle
    ),
    DraftCase(
        name: "a text that the server refuses",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createDraft: [.badRequest(.init(body: .json(.init(message: "text must have 1 to 200 characters"))))]
        ),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"], inputs: ["createDraft g1 лук -"], error: .badText, step: .idle
    ),
    DraftCase(
        name: "a refused request loads the profile",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(grouped)))],
            createDraft: [.forbidden(.init(body: .json(.init(message: "AI consent is required"))))]
        ),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft", "getMe"], inputs: ["createDraft g1 лук -"], error: nil, step: .idle
    ),
    DraftCase(
        name: "a server error of the request",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createDraft: [.internalServerError(.init(body: .json(.init(message: "internal error"))))]
        ),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"], inputs: ["createDraft g1 лук -"], error: .unavailable, step: .idle
    ),
]

@MainActor
@Test(arguments: draftCases)
func cardDraft(_ c: DraftCase) async throws {
    let api = FakeAPI(c.answers)
    let profile = Profile(api: api)
    try await profile.load()
    let draft = CardDraft(api: api, profile: profile)

    var thrown: DraftError?
    do {
        try await c.action(draft)
    } catch let error as DraftError {
        thrown = error
    }

    #expect(thrown == c.error)
    #expect(api.calls == c.calls)
    #expect(api.inputs == c.inputs)
    #expect(draft.step == c.step)
}

@MainActor
@Test func cardDraftRequestThrowingEndsWait() async throws {
    let api = FakeAPI(.init(getMe: [.ok(.init(body: .json(grouped)))]))
    let profile = Profile(api: api)
    try await profile.load()
    let draft = CardDraft(api: api, profile: profile)

    await #expect(throws: FakeAPI.Empty.self) {
        try await draft.request(text: "лук")
    }
    #expect(draft.step == .idle)
}
