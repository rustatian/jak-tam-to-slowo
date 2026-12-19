import Foundation
import Testing

@testable import Slowo

let lukDraft = Components.Schemas.CardCreate(
    pl: "Łuk", ru: "Лук", examplePl: "Strzelam z łuku.", exampleRu: "Я стреляю из лука.",
    meaningRu: "оружие", alternativesPl: [], alternativesRu: []
)
let idiomDraft = Components.Schemas.CardCreate(
    pl: "Prosto z mostu", ru: "Прямо, без обиняков", examplePl: "Powiedział mi prosto z mostu.", exampleRu: "Он сказал мне прямо.",
    meaningRu: "откровенно", alternativesPl: ["Bez ogródek"], alternativesRu: ["Откровенно"], kind: .idiom
)

func okDraft(_ cards: [Components.Schemas.CardCreate]) -> Operations.CreateDraft.Output {
    .ok(.init(body: .json(.init(cards: cards))))
}

struct DraftCase: Sendable, CustomTestStringConvertible {
    let name: String
    let answers: FakeAPI.Answers
    let action: @Sendable @MainActor (CardDraft) async throws -> Void
    let calls: [String]
    let inputs: [String]
    var error: DraftError?
    var cards: [Components.Schemas.CardCreate] = []

    var testDescription: String { name }
}

let draftCases: [DraftCase] = [
    DraftCase(
        name: "a draft with one meaning returns one card",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], createDraft: [okDraft([domDraft])]),
        action: { try await $0.request(text: "dom") },
        calls: ["getMe", "createDraft"],
        inputs: ["createDraft g1 dom"],
        cards: [domDraft]
    ),
    DraftCase(
        name: "a word with multiple meanings returns all cards in order",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], createDraft: [okDraft([domDraft, lukDraft])]),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"],
        inputs: ["createDraft g1 лук"],
        cards: [domDraft, lukDraft]
    ),
    DraftCase(
        name: "an idiom draft sends kind idiom and keeps the idiom kind",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], createDraft: [okDraft([idiomDraft])]),
        action: { try await $0.request(text: "prosto z mostu", kind: .idiom) },
        calls: ["getMe", "createDraft"],
        inputs: ["createDraft g1 prosto z mostu kind=idiom"],
        cards: [idiomDraft]
    ),
    DraftCase(
        name: "the text of a request is trimmed",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], createDraft: [okDraft([domDraft])]),
        action: { try await $0.request(text: " лук \n") },
        calls: ["getMe", "createDraft"],
        inputs: ["createDraft g1 лук"],
        cards: [domDraft]
    ),
    DraftCase(
        name: "a refused draft",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createDraft: [.unprocessableContent(.init(body: .json(.init(error: .refused, message: "refused"))))]
        ),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"], inputs: ["createDraft g1 лук"], error: .refused
    ),
    DraftCase(
        name: "an invalid draft",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createDraft: [.unprocessableContent(.init(body: .json(.init(error: .invalid, message: "invalid"))))]
        ),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"], inputs: ["createDraft g1 лук"], error: .invalid
    ),
    DraftCase(
        name: "a rate-limited draft",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createDraft: [.tooManyRequests(.init(body: .json(.init(message: "too many AI requests"))))]
        ),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"], inputs: ["createDraft g1 лук"], error: .tooManyRequests
    ),
    DraftCase(
        name: "an unavailable model",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createDraft: [.serviceUnavailable(.init(body: .json(.init(message: "ai unavailable"))))]
        ),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"], inputs: ["createDraft g1 лук"], error: .unavailable
    ),
    DraftCase(
        name: "a 200 draft with no cards is invalid",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], createDraft: [okDraft([])]),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"], inputs: ["createDraft g1 лук"], error: .invalid
    ),
    DraftCase(
        name: "a text that the server refuses",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createDraft: [.badRequest(.init(body: .json(.init(message: "text must have 1 to 200 characters"))))]
        ),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"], inputs: ["createDraft g1 лук"], error: .badText
    ),
    DraftCase(
        name: "a refused request loads the profile",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(grouped)))],
            createDraft: [.forbidden(.init(body: .json(.init(message: "AI consent is required"))))]
        ),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft", "getMe"], inputs: ["createDraft g1 лук"]
    ),
    DraftCase(
        name: "a server error of the request",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createDraft: [.internalServerError(.init(body: .json(.init(message: "internal error"))))]
        ),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe", "createDraft"], inputs: ["createDraft g1 лук"], error: .unavailable
    ),
    DraftCase(
        name: "without a group nothing is sent",
        answers: .init(getMe: [.ok(.init(body: .json(alone)))]),
        action: { try await $0.request(text: "лук") },
        calls: ["getMe"], inputs: []
    ),
]

@MainActor
@Test(arguments: draftCases)
func cardDraft(_ c: DraftCase) async throws {
    let api = FakeAPI(c.answers)
    let profile = Profile(api: api)
    try await profile.load()
    let draft = CardDraft(api: api, profile: profile, collection: Cards(api: api, profile: profile))

    var thrown: DraftError?
    do {
        try await c.action(draft)
    } catch let error as DraftError {
        thrown = error
    }

    #expect(thrown == c.error)
    #expect(api.calls == c.calls)
    #expect(api.inputs == c.inputs)
    #expect(draft.cards == c.cards.enumerated().map { DraftItem(id: $0.offset, fields: CardFields($0.element)) })
    #expect(draft.waiting == false)
}

@MainActor
@Test func cardDraftRequestThrowingEndsWait() async throws {
    let api = FakeAPI(.init(getMe: [.ok(.init(body: .json(grouped)))]))
    let profile = Profile(api: api)
    try await profile.load()
    let draft = CardDraft(api: api, profile: profile, collection: Cards(api: api, profile: profile))

    await #expect(throws: FakeAPI.Empty.self) {
        try await draft.request(text: "лук")
    }
    #expect(draft.waiting == false)
}

struct DraftBatchCase: Sendable, CustomTestStringConvertible {
    let name: String
    let drafts: [Components.Schemas.CardCreate]
    var getMe = 1
    var createCard: [Operations.CreateCard.Output] = []
    var updateCard: [Operations.UpdateCard.Output] = []
    let action: @Sendable @MainActor (CardDraft) async throws -> Void
    var error: CardError?
    var created: [Components.Schemas.CardCreate] = []
    var left: [Int] = []

    var testDescription: String { name }
}

let domDraftSent = CardFields(domDraft).create
let createdDom: Operations.CreateCard.Output = .created(.init(body: .json(dom)))
let createdLuk: Operations.CreateCard.Output = .created(.init(body: .json(luk)))
let rejectedCard: Operations.CreateCard.Output = .badRequest(.init(body: .json(.init(message: "pl must have 1 to 200 characters"))))
let forbiddenCard: Operations.CreateCard.Output = .forbidden(.init(body: .json(.init(message: "not a member of this group"))))

let draftBatchCases: [DraftBatchCase] = [
    DraftBatchCase(
        name: "saveAll creates every card in order",
        drafts: [domDraft, lukDraft], createCard: [createdDom, createdLuk],
        action: {
            let result = try await $0.saveAll()
            #expect(result == .saved([dom, luk]))
        },
        created: [domDraftSent, lukDraft], left: []
    ),
    DraftBatchCase(
        name: "saveAll failure keeps unsaved meanings",
        drafts: [domDraft, lukDraft], createCard: [createdDom, rejectedCard],
        action: { try await $0.saveAll() },
        error: .rejected,
        created: [domDraftSent, lukDraft], left: [1]
    ),
    DraftBatchCase(
        name: "remove drops one meaning before saveAll",
        drafts: [domDraft, lukDraft], createCard: [createdLuk],
        action: { draft in
            draft.remove(0)
            let result = try await draft.saveAll()
            #expect(result == .saved([luk]))
        },
        created: [lukDraft], left: []
    ),
    DraftBatchCase(
        name: "merge updates existing card and removes merged item",
        drafts: [domDraft, lukDraft],
        updateCard: [.ok(.init(body: .json(dom)))],
        action: { draft in
            let result = try await draft.merge(0, into: dom.id, change: .init(alternativesPl: ["Chata"]))
            #expect(result == .merged(dom))
        },
        left: [1]
    ),
    DraftBatchCase(
        name: "lost membership clears remaining drafts",
        drafts: [domDraft, lukDraft], getMe: 2, createCard: [forbiddenCard],
        action: {
            let result = try await $0.saveAll()
            #expect(result == .saved([]))
        },
        created: [domDraftSent], left: []
    ),
    DraftBatchCase(
        name: "lost membership on second card returns created prefix and clears remaining drafts",
        drafts: [domDraft, lukDraft], getMe: 2, createCard: [createdDom, forbiddenCard],
        action: {
            let result = try await $0.saveAll()
            #expect(result == .saved([dom]))
        },
        created: [domDraftSent, lukDraft], left: []
    ),
    DraftBatchCase(
        name: "merge returning nil clears remaining drafts",
        drafts: [domDraft, lukDraft], getMe: 2, updateCard: [.forbidden(.init(body: .json(.init(message: "not a member of this group"))))],
        action: { draft in
            let result = try await draft.merge(0, into: dom.id, change: .init(alternativesPl: ["Chata"]))
            #expect(result == .lostMembership)
        },
        left: []
    ),
    DraftBatchCase(
        name: "reset clears all drafts",
        drafts: [domDraft, lukDraft],
        action: { $0.reset() },
        left: []
    ),
]

@MainActor
@Test(arguments: draftBatchCases)
func cardDraftBatch(_ c: DraftBatchCase) async throws {
    let api = FakeAPI(.init(
        getMe: Array(repeating: .ok(.init(body: .json(grouped))), count: c.getMe),
        createCard: c.createCard,
        updateCard: c.updateCard,
        createDraft: [okDraft(c.drafts)]
    ))
    let profile = Profile(api: api)
    try await profile.load()
    let draft = CardDraft(api: api, profile: profile, collection: Cards(api: api, profile: profile))
    try await draft.request(text: "лук")

    var thrown: CardError?
    do {
        try await c.action(draft)
    } catch let error as CardError {
        thrown = error
    }

    #expect(thrown == c.error)
    #expect(api.created == c.created)
    #expect(draft.cards.map(\.id) == c.left)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func cardDraftStaleRequestDroppedAfterReset() async throws {
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (release, markRelease) = AsyncStream.makeStream(of: Void.self)
    defer { markRelease.finish() }
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createDraft: [okDraft([domDraft, lukDraft])]
        ),
        holdCreateDraft: { _ in
            markEntered.yield()
            markEntered.finish()
            for await _ in release { break }
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let draft = CardDraft(api: api, profile: profile, collection: Cards(api: api, profile: profile))

    let task = Task { try await draft.request(text: "лук") }
    for await _ in entered { break }
    draft.reset()
    markRelease.yield()
    markRelease.finish()
    try await task.value

    #expect(api.inputs == ["createDraft g1 лук"])
    #expect(draft.cards.isEmpty)
    #expect(draft.waiting == false)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func cardDraftStaleForbiddenDoesNotClearNewBatch() async throws {
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (release, markRelease) = AsyncStream.makeStream(of: Void.self)
    defer { markRelease.finish() }
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            createDraft: [
                .forbidden(.init(body: .json(.init(message: "not a member of this group")))),
                okDraft([domDraft]),
            ]
        ),
        holdGetMe: { call in
            guard call == 2 else { return }
            markEntered.yield()
            markEntered.finish()
            for await _ in release { break }
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let draft = CardDraft(api: api, profile: profile, collection: Cards(api: api, profile: profile))

    let staleTask = Task { try await draft.request(text: "dom") }
    for await _ in entered { break }
    try await draft.request(text: "лук")
    #expect(draft.cards == [DraftItem(id: 0, fields: CardFields(domDraft))])

    markRelease.yield()
    markRelease.finish()
    try await staleTask.value

    #expect(api.inputs == ["createDraft g1 dom", "createDraft g1 лук"])
    #expect(draft.cards == [DraftItem(id: 0, fields: CardFields(domDraft))])
}

@MainActor
@Test func synonymCandidatesDeduplicatesByCardId() async throws {
    let otherKind = Components.Schemas.Card(
        id: "c-idiom", kind: .idiom, pl: "Dom wariatów", ru: "Сумасшедший дом",
        examplePl: "To dom wariatów.", exampleRu: "Это сумасшедший дом.",
        meaningRu: "суета", alternativesPl: [], alternativesRu: []
    )
    let api = FakeAPI(.init(
        getMe: [.ok(.init(body: .json(grouped)))],
        listCardsByQuery: [
            "Dom": [.ok(.init(body: .json(.init(cards: [dom, luk, otherKind]))))],
            "Дом": [.ok(.init(body: .json(.init(cards: [dom]))))],
        ]
    ))
    let profile = Profile(api: api)
    try await profile.load()
    let cards = Cards(api: api, profile: profile)

    let found = try await cards.synonymCandidates(pl: "Dom", ru: "Дом", kind: .translation)
    #expect(found.map(\.id) == [dom.id, luk.id])
    #expect(Set(api.inputs) == Set([
        "listCards g1 Dom kind=translation limit=50",
        "listCards g1 Дом kind=translation limit=50",
    ]))
}

@MainActor
@Test func cardDraftSaveAllReloadsCollectionOnce() async throws {
    let api = FakeAPI(.init(
        getMe: [.ok(.init(body: .json(grouped)))],
        createCard: [createdDom, createdLuk],
        listCards: [
            .ok(.init(body: .json(.init(cards: [cebula])))),
            .ok(.init(body: .json(.init(cards: [cebula, dom, luk])))),
        ],
        createDraft: [okDraft([domDraft, lukDraft])]
    ))
    let profile = Profile(api: api)
    try await profile.load()
    let cards = Cards(api: api, profile: profile)
    try await cards.load(query: "")
    let draft = CardDraft(api: api, profile: profile, collection: cards)
    try await draft.request(text: "лук")

    let result = try await draft.saveAll()
    #expect(result == .saved([dom, luk]))
    #expect(api.calls.count { $0 == "listCards" } == 2)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func cardDraftSaveAllGuardsConcurrencyAndReset() async throws {
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (release, markRelease) = AsyncStream.makeStream(of: Void.self)
    defer { markRelease.finish() }
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createCard: [createdDom, createdLuk],
            createDraft: [okDraft([domDraft, lukDraft])]
        ),
        holdCreateCard: { call in
            guard call == 1 else { return }
            markEntered.yield()
            markEntered.finish()
            for await _ in release { break }
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let draft = CardDraft(api: api, profile: profile, collection: Cards(api: api, profile: profile))
    try await draft.request(text: "лук")

    let firstSave = Task { try await draft.saveAll() }
    for await _ in entered { break }
    #expect(draft.saving)
    let duplicateSave = try await draft.saveAll()
    #expect(duplicateSave == .superseded)
    draft.reset()
    markRelease.yield()
    markRelease.finish()

    let firstResult = try await firstSave.value
    #expect(firstResult == .superseded)
    #expect(draft.cards.isEmpty)
    #expect(!draft.saving)
}

@MainActor
@Test func cardDraftSaveAllClearsBatchOnGroupChange() async throws {
    let api = FakeAPI(.init(
        getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(inG2)))],
        createDraft: [okDraft([domDraft, lukDraft])]
    ))
    let profile = Profile(api: api)
    try await profile.load()
    let draft = CardDraft(api: api, profile: profile, collection: Cards(api: api, profile: profile))
    try await draft.request(text: "лук")

    try await profile.load()
    let result = try await draft.saveAll()
    #expect(result == .superseded)
    #expect(draft.cards.isEmpty)
    #expect(api.created.isEmpty)
}
