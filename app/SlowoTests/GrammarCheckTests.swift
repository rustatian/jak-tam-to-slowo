import Foundation
import Testing

@testable import Slowo

/// The texts of card N of the live check of #147.
let napisalamDraft = Components.Schemas.CardCreate(
    pl: "napisałam", ru: "", examplePl: "Wczoraj ___ list do babci.", exampleRu: "", meaningRu: "", alternativesPl: [], alternativesRu: [],
    kind: .grammar,
    grammar: .init(
        topic: "czas", used: "napiszę", right: "napisałam", hint: "(napisać)", facts: [], slots: [],
        rule: "O tym, co było wczoraj, mówimy w czasie przeszłym: napisałam.", examples: ["Wczoraj napisałam list.", "Wczoraj byłam w kinie."]
    )
)

func checkOK(_ cards: [Components.Schemas.CardCreate] = []) -> Operations.CreateGrammarCheck.Output {
    .ok(.init(body: .json(.init(cards: cards))))
}

struct CheckCase: Sendable, CustomTestStringConvertible {
    let name: String
    let answers: FakeAPI.Answers
    let action: @Sendable @MainActor (GrammarCheck) async throws -> Void
    let calls: [String]
    let inputs: [String]
    var error: GrammarCheckError?
    /// The cards of the check that the model holds, in the order of the check.
    var cards: [Components.Schemas.CardCreate] = []
    var clean = false

    var testDescription: String { name }
}

let checkCases: [CheckCase] = [
    CheckCase(
        name: "a check with two mistakes gives two cards",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [checkOK([psyDraft, napisalamDraft])]
        ),
        action: { try await $0.request(text: "dwa piesy") },
        calls: ["getMe", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy"],
        cards: [psyDraft, napisalamDraft]
    ),
    CheckCase(
        name: "a check with an empty list found no mistake",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [checkOK()]
        ),
        action: { try await $0.request(text: "dwa piesy") },
        calls: ["getMe", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy"],
        clean: true
    ),
    CheckCase(
        name: "the text of a request is trimmed",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [checkOK()]
        ),
        action: { try await $0.request(text: " dwa piesy \n") },
        calls: ["getMe", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy"],
        clean: true
    ),
    CheckCase(
        name: "a line break in the text becomes a space",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [checkOK()]
        ),
        action: { try await $0.request(text: "dwa\npiesy") },
        calls: ["getMe", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy"],
        clean: true
    ),
    CheckCase(
        name: "a run of line breaks in the text becomes one space",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [checkOK()]
        ),
        action: { try await $0.request(text: "dwa\n\npiesy") },
        calls: ["getMe", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy"],
        clean: true
    ),
    CheckCase(
        name: "a refused check",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [.unprocessableContent(.init(body: .json(.init(error: .refused, message: "refused"))))]
        ),
        action: { try await $0.request(text: "dwa piesy") },
        calls: ["getMe", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy"],
        error: .refused
    ),
    CheckCase(
        name: "an invalid check",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [.unprocessableContent(.init(body: .json(.init(error: .invalid, message: "invalid"))))]
        ),
        action: { try await $0.request(text: "dwa piesy") },
        calls: ["getMe", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy"],
        error: .invalid
    ),
    CheckCase(
        name: "a rate-limited check",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [.tooManyRequests(.init(body: .json(.init(message: "too many AI requests"))))]
        ),
        action: { try await $0.request(text: "dwa piesy") },
        calls: ["getMe", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy"],
        error: .tooManyRequests
    ),
    CheckCase(
        name: "an unavailable model",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [.serviceUnavailable(.init(body: .json(.init(message: "ai unavailable"))))]
        ),
        action: { try await $0.request(text: "dwa piesy") },
        calls: ["getMe", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy"],
        error: .unavailable
    ),
    CheckCase(
        name: "a card with no grammar member",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [checkOK([domDraft])]
        ),
        action: { try await $0.request(text: "dwa piesy") },
        calls: ["getMe", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy"],
        error: .invalid
    ),
    CheckCase(
        name: "a text that the server refuses",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [.badRequest(.init(body: .json(.init(message: "text must have 1 to 500 characters"))))]
        ),
        action: { try await $0.request(text: "dwa piesy") },
        calls: ["getMe", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy"],
        error: .badText
    ),
    CheckCase(
        name: "a refused request loads the profile",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(grouped)))],
            createGrammarCheck: [.forbidden(.init(body: .json(.init(message: "AI consent is required"))))]
        ),
        action: { try await $0.request(text: "dwa piesy") },
        calls: ["getMe", "createGrammarCheck", "getMe"],
        inputs: ["createGrammarCheck g1 dwa piesy"]
    ),
    CheckCase(
        name: "a server error of the request",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [.internalServerError(.init(body: .json(.init(message: "internal error"))))]
        ),
        action: { try await $0.request(text: "dwa piesy") },
        calls: ["getMe", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy"],
        error: .unavailable
    ),
    CheckCase(
        name: "the same text after a failure starts a new check",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [.internalServerError(.init(body: .json(.init(message: "internal error")))), checkOK()]
        ),
        action: { check in
            try? await check.request(text: "dwa piesy")
            try await check.request(text: "dwa piesy")
        },
        calls: ["getMe", "createGrammarCheck", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy", "createGrammarCheck g1 dwa piesy"],
        clean: true
    ),
    CheckCase(
        name: "reset removes the result of a check with no mistake",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createGrammarCheck: [checkOK()]
        ),
        action: { check in
            try await check.request(text: "dwa piesy")
            check.reset()
        },
        calls: ["getMe", "createGrammarCheck"],
        inputs: ["createGrammarCheck g1 dwa piesy"]
    ),
    CheckCase(
        name: "without a group nothing is sent",
        answers: .init(getMe: [.ok(.init(body: .json(alone)))]),
        action: { try await $0.request(text: "dwa piesy") },
        calls: ["getMe"], inputs: []
    ),
]

@MainActor
@Test(arguments: checkCases)
func grammarCheck(_ c: CheckCase) async throws {
    let api = FakeAPI(c.answers)
    let profile = Profile(api: api)
    try await profile.load()
    let check = GrammarCheck(api: api, profile: profile, collection: Cards(api: api, profile: profile))

    var thrown: GrammarCheckError?
    do {
        try await c.action(check)
    } catch let error as GrammarCheckError {
        thrown = error
    }

    #expect(thrown == c.error)
    #expect(api.calls == c.calls)
    #expect(api.inputs == c.inputs)
    #expect(check.cards == c.cards.enumerated().compactMap { GrammarFields(id: $0.offset, $0.element) })
    #expect(check.clean == c.clean)
    #expect(check.waiting == false)
}

@MainActor
@Test func grammarRequestThrowingEndsWait() async throws {
    let api = FakeAPI(.init(getMe: [.ok(.init(body: .json(grouped)))]))
    let profile = Profile(api: api)
    try await profile.load()
    let check = GrammarCheck(api: api, profile: profile, collection: Cards(api: api, profile: profile))

    await #expect(throws: FakeAPI.Empty.self) { try await check.request(text: "dwa piesy") }
    #expect(check.waiting == false)
}

/// `psyDraft` after a change of the answer to `psiaki`.
let psiakiDraft: Components.Schemas.CardCreate = {
    var card = psyDraft
    card.pl = "psiaki"
    card.alternativesPl = []
    return card
}()

let cardCreated: Operations.CreateCard.Output = .created(.init(body: .json(psy)))
let cardRefused: Operations.CreateCard.Output = .badRequest(.init(body: .json(.init(message: "pl must have 1 to 200 characters"))))
let cardForbidden: Operations.CreateCard.Output = .forbidden(.init(body: .json(.init(message: "not a member of this group"))))

struct SaveCase: Sendable, CustomTestStringConvertible {
    let name: String
    /// The cards of the done check.
    let drafts: [Components.Schemas.CardCreate]
    var getMe = 1
    var createCard: [Operations.CreateCard.Output] = []
    let action: @Sendable @MainActor (GrammarCheck) async throws -> Void
    var error: CardError?
    /// The bodies of the `createCard` calls, in the order of the calls.
    var created: [Components.Schemas.CardCreate] = []
    /// The IDs of the cards that stay in the model.
    var left: [Int] = []

    var testDescription: String { name }
}

let saveCases: [SaveCase] = [
    SaveCase(
        name: "save creates each card in the order of the screen",
        drafts: [psyDraft, napisalamDraft], createCard: [cardCreated, cardCreated],
        action: {
            let ok = try await $0.save()
            #expect(ok)
        },
        created: [psyDraft, napisalamDraft], left: []
    ),
    SaveCase(
        name: "a changed answer goes out with no other answers",
        drafts: [psyDraft, napisalamDraft], createCard: [cardCreated, cardCreated],
        action: { check in
            check.cards[0].pl = "psiaki"
            let ok = try await check.save()
            #expect(ok)
        },
        created: [psiakiDraft, napisalamDraft], left: []
    ),
    SaveCase(
        name: "a refused card stops the save",
        drafts: [psyDraft, napisalamDraft, psyDraft], createCard: [cardCreated, cardRefused],
        action: { try await $0.save() },
        error: .rejected,
        created: [psyDraft, napisalamDraft], left: [1, 2]
    ),
    SaveCase(
        name: "a second save sends only the cards that are left",
        drafts: [psyDraft, napisalamDraft, psyDraft], createCard: [cardCreated, cardRefused, cardCreated, cardCreated],
        action: { check in
            _ = try? await check.save()
            let ok = try await check.save()
            #expect(ok)
        },
        created: [psyDraft, napisalamDraft, napisalamDraft, psyDraft], left: []
    ),
    SaveCase(
        name: "a lost membership ends the save",
        drafts: [psyDraft, napisalamDraft], getMe: 2, createCard: [cardForbidden],
        action: {
            let ok = try await $0.save()
            #expect(ok == false)
        },
        created: [psyDraft], left: []
    ),
    SaveCase(
        name: "remove takes one card",
        drafts: [psyDraft, napisalamDraft],
        action: { $0.remove(0) },
        left: [1]
    ),
    SaveCase(
        name: "the removal of each card leaves no card",
        drafts: [psyDraft, napisalamDraft],
        action: { check in
            check.remove(0)
            check.remove(1)
        },
        left: []
    ),
    SaveCase(
        name: "a removed card is not saved",
        drafts: [psyDraft, napisalamDraft], createCard: [cardCreated],
        action: { check in
            check.remove(0)
            try await check.save()
        },
        created: [napisalamDraft], left: []
    ),
    SaveCase(
        name: "reset removes the cards",
        drafts: [psyDraft, napisalamDraft],
        action: { $0.reset() },
        left: []
    ),
]

@MainActor
@Test(arguments: saveCases)
func grammarCheckSave(_ c: SaveCase) async throws {
    let api = FakeAPI(.init(
        getMe: Array(repeating: .ok(.init(body: .json(grouped))), count: c.getMe), createCard: c.createCard,
        createGrammarCheck: [checkOK(c.drafts)]
    ))
    let profile = Profile(api: api)
    try await profile.load()
    let check = GrammarCheck(api: api, profile: profile, collection: Cards(api: api, profile: profile))
    try await check.request(text: "dwa piesy")

    var thrown: CardError?
    do {
        try await c.action(check)
    } catch let error as CardError {
        thrown = error
    }

    #expect(thrown == c.error)
    #expect(api.created == c.created)
    #expect(check.cards.map(\.id) == c.left)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func grammarCheckIgnoresResponseAfterGroupSwitch() async throws {
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (release, markRelease) = AsyncStream.makeStream(of: Void.self)
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(inG2)))],
            createGrammarCheck: [checkOK([psyDraft])]
        ),
        holdCreateGrammarCheck: { _ in
            markEntered.yield()
            markEntered.finish()
            for await _ in release { break }
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let check = GrammarCheck(api: api, profile: profile, collection: Cards(api: api, profile: profile))

    let request = Task { try await check.request(text: "dwa piesy") }
    for await _ in entered { break }

    try await profile.load()
    markRelease.yield()
    markRelease.finish()
    try await request.value

    #expect(check.cards.isEmpty)
    #expect(check.waiting == false)
}
