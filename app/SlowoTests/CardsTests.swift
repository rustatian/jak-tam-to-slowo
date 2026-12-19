import Foundation
import Testing

@testable import Slowo

let cebula = Components.Schemas.Card(
    id: "c1", kind: .translation, pl: "Cebula", ru: "Лук", examplePl: "Kroję cebulę.", exampleRu: "Я режу лук.", meaningRu: "овощ",
    alternativesPl: [], alternativesRu: []
)
let dom = Components.Schemas.Card(
    id: "c2", kind: .translation, pl: "Dom", ru: "Дом", examplePl: "To jest dom.", exampleRu: "Это дом.", meaningRu: "здание",
    alternativesPl: ["Domek"], alternativesRu: []
)
let rule = Components.Schemas.Card(
    id: "c3", kind: .grammar, pl: "Dom", ru: "Дом", examplePl: "To jest dom.", exampleRu: "Это дом.", meaningRu: "здание",
    alternativesPl: ["Domek"], alternativesRu: []
)
let luk = Components.Schemas.Card(
    id: "c4", kind: .translation, pl: "Łuk", ru: "Лук", examplePl: "To jest łuk.", exampleRu: "Это лук.", meaningRu: "оружие",
    alternativesPl: [], alternativesRu: []
)
let slowo = Components.Schemas.Card(
    id: "c5", kind: .translation, pl: "Słowo", ru: "Слово", examplePl: "To jest słowo.", exampleRu: "Это слово.", meaningRu: "единица языка",
    alternativesPl: [], alternativesRu: []
)
let zaba = Components.Schemas.Card(
    id: "c6", kind: .translation, pl: "Żaba", ru: "Лягушка", examplePl: "To jest żaba.", exampleRu: "Это лягушка.", meaningRu: "животное",
    alternativesPl: [], alternativesRu: []
)
let zamek = Components.Schemas.Card(
    id: "c7", kind: .translation, pl: "Zamek", ru: "Замок", examplePl: "To jest zamek.", exampleRu: "Это замок.", meaningRu: "крепость",
    alternativesPl: [], alternativesRu: []
)
let idiom = Components.Schemas.Card(
    id: "c9", kind: .idiom, pl: "Prosto z mostu", ru: "Прямо, без обиняков", examplePl: "Powiedział mi prosto z mostu.", exampleRu: "Он сказал мне прямо.", meaningRu: "откровенно",
    alternativesPl: ["Bez ogródek"], alternativesRu: ["Откровенно"]
)
/// A grammar card with its gap sentence and its grammar texts.
let psy = Components.Schemas.Card(
    id: "c8", kind: .grammar, pl: "psy", ru: "", examplePl: "Na podwórku biegają dwa ___.", exampleRu: "", meaningRu: "",
    alternativesPl: [], alternativesRu: [],
    grammar: .init(
        topic: "e ruchome", used: "piesy", right: "psy", hint: "(pies)", facts: [], slots: [],
        rule: "W liczbie mnogiej „pies” traci „e”: psy.", examples: ["pies → psy", "dom → domy", "kobieta → kobiety"]
    )
)
/// The cards of one full page of the list.
let many = (1...50).map { i in
    Components.Schemas.Card(
        id: "m\(i)", kind: .translation, pl: "Słowo \(i)", ru: "Слово \(i)", examplePl: "To jest słowo \(i).", exampleRu: "Это слово \(i).", meaningRu: "единица языка",
        alternativesPl: [], alternativesRu: []
    )
}

struct CardsCase: Sendable, CustomTestStringConvertible {
    let name: String
    let answers: FakeAPI.Answers
    let action: @Sendable @MainActor (Cards, Profile) async throws -> Void
    let calls: [String]
    let inputs: [String]
    let error: CardError?
    let cards: [Components.Schemas.Card]?
    let query: String
    var next: String?

    var testDescription: String { name }
}

let cardsCases: [CardsCase] = [
    CardsCase(
        name: "load reads the cards of the group",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], listCards: [.ok(.init(body: .json(.init(cards: [cebula, dom]))))]),
        action: { cards, _ in try await cards.load(query: "") },
        calls: ["getMe", "listCards"], inputs: ["listCards g1 - limit=50"], error: nil, cards: [cebula, dom], query: ""
    ),
    CardsCase(
        name: "load filters by kind and keeps the filter on loadMore and reload",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: [idiom], next: "k1")))),
                .ok(.init(body: .json(.init(cards: [])))),
            ]
        ),
        action: { cards, _ in
            try await cards.load(query: "", kinds: [.idiom])
            try await cards.loadMore()
        },
        calls: ["getMe", "listCards", "listCards"],
        inputs: ["listCards g1 - kind=idiom limit=50", "listCards g1 - kind=idiom limit=50 after=k1"],
        error: nil, cards: [idiom], query: ""
    ),
    CardsCase(
        name: "a search text goes to the server",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], listCards: [.ok(.init(body: .json(.init(cards: [dom]))))]),
        action: { cards, _ in try await cards.load(query: "dom") },
        calls: ["getMe", "listCards"], inputs: ["listCards g1 dom limit=50"], error: nil, cards: [dom], query: "dom"
    ),
    CardsCase(
        name: "a search text is trimmed",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], listCards: [.ok(.init(body: .json(.init(cards: [dom]))))]),
        action: { cards, _ in try await cards.load(query: " do m \n") },
        calls: ["getMe", "listCards"], inputs: ["listCards g1 do m limit=50"], error: nil, cards: [dom], query: "do m"
    ),
    CardsCase(
        name: "the list keeps the order of the answer",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], listCards: [.ok(.init(body: .json(.init(cards: [dom, cebula]))))]),
        action: { cards, _ in try await cards.load(query: "d") },
        calls: ["getMe", "listCards"], inputs: ["listCards g1 d limit=50"], error: nil, cards: [dom, cebula], query: "d"
    ),
    CardsCase(
        name: "a text of spaces is no search",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], listCards: [.ok(.init(body: .json(.init(cards: [cebula]))))]),
        action: { cards, _ in try await cards.load(query: " \n ") },
        calls: ["getMe", "listCards"], inputs: ["listCards g1 - limit=50"], error: nil, cards: [cebula], query: ""
    ),
    CardsCase(
        name: "a grammar card is in the list",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], listCards: [.ok(.init(body: .json(.init(cards: [cebula, psy, dom]))))]),
        action: { cards, _ in try await cards.load(query: "") },
        calls: ["getMe", "listCards"], inputs: ["listCards g1 - limit=50"], error: nil, cards: [cebula, psy, dom], query: ""
    ),
    CardsCase(
        name: "a group with no cards has an empty list",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], listCards: [.ok(.init(body: .json(.init(cards: []))))]),
        action: { cards, _ in try await cards.load(query: "") },
        calls: ["getMe", "listCards"], inputs: ["listCards g1 - limit=50"], error: nil, cards: [], query: ""
    ),
    CardsCase(
        name: "without a group nothing loads",
        answers: .init(getMe: [.ok(.init(body: .json(alone)))]),
        action: { cards, _ in try await cards.load(query: "") },
        calls: ["getMe"], inputs: [], error: nil, cards: nil, query: ""
    ),
    CardsCase(
        name: "a removed member has no list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: [cebula])))),
                .forbidden(.init(body: .json(.init(message: "not a member of this group")))),
            ]
        ),
        action: { cards, _ in
            try await cards.load(query: "ceb")
            try await cards.load(query: "ceb")
        },
        calls: ["getMe", "listCards", "listCards", "getMe"], inputs: ["listCards g1 ceb limit=50", "listCards g1 ceb limit=50"], error: nil, cards: nil, query: ""
    ),
    CardsCase(
        name: "a failed load has no list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.internalServerError(.init(body: .json(.init(message: "internal error"))))]
        ),
        action: { cards, _ in try await cards.load(query: "") },
        calls: ["getMe", "listCards"], inputs: ["listCards g1 - limit=50"], error: .unexpected, cards: nil, query: ""
    ),
    CardsCase(
        name: "a failed reload keeps the list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: [cebula])))),
                .internalServerError(.init(body: .json(.init(message: "internal error")))),
            ]
        ),
        action: { cards, _ in
            try await cards.load(query: "")
            try await cards.load(query: "")
        },
        calls: ["getMe", "listCards", "listCards"], inputs: ["listCards g1 - limit=50", "listCards g1 - limit=50"], error: .unexpected, cards: [cebula], query: ""
    ),
    CardsCase(
        name: "a refused search text keeps the list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: [cebula])))),
                .badRequest(.init(body: .json(.init(message: "q must have at most 200 characters")))),
            ]
        ),
        action: { cards, _ in
            try await cards.load(query: "ceb")
            try await cards.load(query: "x")
        },
        calls: ["getMe", "listCards", "listCards"], inputs: ["listCards g1 ceb limit=50", "listCards g1 x limit=50"], error: .unexpected, cards: [cebula], query: "ceb"
    ),
    CardsCase(
        name: "a move to another group clears the old list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(inG2)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: [cebula])))),
                .internalServerError(.init(body: .json(.init(message: "internal error")))),
            ]
        ),
        action: { cards, profile in
            try await cards.load(query: "ceb")
            try await profile.load()
            try await cards.load(query: "ceb")
        },
        calls: ["getMe", "listCards", "getMe", "listCards"], inputs: ["listCards g1 ceb limit=50", "listCards g2 ceb limit=50"], error: .unexpected, cards: nil, query: ""
    ),
    CardsCase(
        name: "load keeps the next value of the page",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], listCards: [.ok(.init(body: .json(.init(cards: [cebula], next: "k1"))))]),
        action: { cards, _ in try await cards.load(query: "") },
        calls: ["getMe", "listCards"], inputs: ["listCards g1 - limit=50"], error: nil, cards: [cebula], query: "", next: "k1"
    ),
    CardsCase(
        name: "loadMore adds the next page",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula], next: "k1")))), .ok(.init(body: .json(.init(cards: [dom]))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "")
            try await cards.loadMore()
        },
        calls: ["getMe", "listCards", "listCards"], inputs: ["listCards g1 - limit=50", "listCards g1 - limit=50 after=k1"], error: nil, cards: [cebula, dom], query: ""
    ),
    CardsCase(
        name: "loadMore sends the search text of the list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [dom], next: "k1")))), .ok(.init(body: .json(.init(cards: []))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            try await cards.loadMore()
        },
        calls: ["getMe", "listCards", "listCards"], inputs: ["listCards g1 o limit=50", "listCards g1 o limit=50 after=k1"], error: nil, cards: [dom], query: "o"
    ),
    CardsCase(
        name: "loadMore after a failed search sends the search text of the list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: [cebula], next: "k1")))),
                .internalServerError(.init(body: .json(.init(message: "internal error")))),
                .ok(.init(body: .json(.init(cards: [dom])))),
            ]
        ),
        action: { cards, _ in
            try await cards.load(query: "")
            try? await cards.load(query: "x")
            try await cards.loadMore()
        },
        calls: ["getMe", "listCards", "listCards", "listCards"], inputs: ["listCards g1 - limit=50", "listCards g1 x limit=50", "listCards g1 - limit=50 after=k1"], error: nil, cards: [cebula, dom], query: ""
    ),
    CardsCase(
        name: "loadMore without a next page calls nothing",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], listCards: [.ok(.init(body: .json(.init(cards: [cebula]))))]),
        action: { cards, _ in
            try await cards.load(query: "")
            try await cards.loadMore()
        },
        calls: ["getMe", "listCards"], inputs: ["listCards g1 - limit=50"], error: nil, cards: [cebula], query: ""
    ),
    CardsCase(
        name: "loadMore keeps grammar cards and drops cards that the list shows",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula], next: "k1")))), .ok(.init(body: .json(.init(cards: [psy, cebula, dom]))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "")
            try await cards.loadMore()
        },
        calls: ["getMe", "listCards", "listCards"], inputs: ["listCards g1 - limit=50", "listCards g1 - limit=50 after=k1"], error: nil, cards: [cebula, psy, dom], query: ""
    ),
    CardsCase(
        name: "a failed loadMore keeps the list and the next value",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: [cebula], next: "k1")))),
                .internalServerError(.init(body: .json(.init(message: "internal error")))),
            ]
        ),
        action: { cards, _ in
            try await cards.load(query: "")
            try await cards.loadMore()
        },
        calls: ["getMe", "listCards", "listCards"], inputs: ["listCards g1 - limit=50", "listCards g1 - limit=50 after=k1"], error: .unexpected, cards: [cebula], query: "", next: "k1"
    ),
    CardsCase(
        name: "a refused loadMore drops the group",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: [cebula], next: "k1")))),
                .forbidden(.init(body: .json(.init(message: "not a member of this group")))),
            ]
        ),
        action: { cards, _ in
            try await cards.load(query: "")
            try await cards.loadMore()
        },
        calls: ["getMe", "listCards", "listCards", "getMe"], inputs: ["listCards g1 - limit=50", "listCards g1 - limit=50 after=k1"], error: nil, cards: nil, query: ""
    ),
    CardsCase(
        name: "a reload keeps the number of cards that the list shows",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: many, next: "k1")))),
                .ok(.init(body: .json(.init(cards: [cebula])))),
                .ok(.init(body: .json(.init(cards: many + [cebula])))),
            ]
        ),
        action: { cards, _ in
            try await cards.load(query: "")
            try await cards.loadMore()
            try await cards.load(query: "")
        },
        calls: ["getMe", "listCards", "listCards", "listCards"], inputs: ["listCards g1 - limit=50", "listCards g1 - limit=50 after=k1", "listCards g1 - limit=51"], error: nil, cards: many + [cebula], query: ""
    ),
    CardsCase(
        name: "a reload counts the grammar cards of the list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: [psy] + many.dropLast(), next: "k1")))),
                .ok(.init(body: .json(.init(cards: [cebula])))),
                .ok(.init(body: .json(.init(cards: [psy] + many.dropLast() + [cebula])))),
            ]
        ),
        action: { cards, _ in
            try await cards.load(query: "")
            try await cards.loadMore()
            try await cards.load(query: "")
        },
        calls: ["getMe", "listCards", "listCards", "listCards"], inputs: ["listCards g1 - limit=50", "listCards g1 - limit=50 after=k1", "listCards g1 - limit=51"], error: nil, cards: [psy] + many.dropLast() + [cebula], query: ""
    ),
    CardsCase(
        name: "a new search text asks for one page",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: many, next: "k1")))),
                .ok(.init(body: .json(.init(cards: [cebula])))),
                .ok(.init(body: .json(.init(cards: [dom])))),
            ]
        ),
        action: { cards, _ in
            try await cards.load(query: "")
            try await cards.loadMore()
            try await cards.load(query: "do")
        },
        calls: ["getMe", "listCards", "listCards", "listCards"], inputs: ["listCards g1 - limit=50", "listCards g1 - limit=50 after=k1", "listCards g1 do limit=50"], error: nil, cards: [dom], query: "do"
    ),
    CardsCase(
        name: "a move to another group clears the next value",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(inG2)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: [cebula], next: "k1")))),
                .internalServerError(.init(body: .json(.init(message: "internal error")))),
            ]
        ),
        action: { cards, profile in
            try await cards.load(query: "")
            try await profile.load()
            try await cards.load(query: "")
        },
        calls: ["getMe", "listCards", "getMe", "listCards"], inputs: ["listCards g1 - limit=50", "listCards g2 - limit=50"], error: .unexpected, cards: nil, query: ""
    ),
    CardsCase(
        name: "an edit loads the list again with its search text",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula, dom])))), .ok(.init(body: .json(.init(cards: [dom]))))],
            updateCard: [.ok(.init(body: .json(dom)))]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            try await cards.update("c1", .init(pl: "Cebulka"))
        },
        calls: ["getMe", "listCards", "updateCard", "listCards"], inputs: ["listCards g1 o limit=50", "updateCard g1 c1 Cebulka", "listCards g1 o limit=50"], error: nil, cards: [dom], query: "o"
    ),
    CardsCase(
        name: "a failed reload after an edit is no error",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula, dom])))), .internalServerError(.init(body: .json(.init(message: "internal error"))))],
            updateCard: [.ok(.init(body: .json(dom)))]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            try await cards.update("c1", .init(pl: "Cebulka"))
        },
        calls: ["getMe", "listCards", "updateCard", "listCards"], inputs: ["listCards g1 o limit=50", "updateCard g1 c1 Cebulka", "listCards g1 o limit=50"], error: nil, cards: [cebula, dom], query: "o"
    ),
    CardsCase(
        name: "a refused edit keeps the list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula]))))],
            updateCard: [.badRequest(.init(body: .json(.init(message: "pl must have 1 to 200 characters"))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            try await cards.update("c1", .init(pl: "x"))
        },
        calls: ["getMe", "listCards", "updateCard"], inputs: ["listCards g1 o limit=50", "updateCard g1 c1 x"], error: .rejected, cards: [cebula], query: "o"
    ),
    CardsCase(
        name: "an edit of an archived card loads the list again",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula, dom])))), .ok(.init(body: .json(.init(cards: [dom]))))],
            updateCard: [.notFound(.init(body: .json(.init(message: "card not found"))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            try await cards.update("c1", .init(pl: "x"))
        },
        calls: ["getMe", "listCards", "updateCard", "listCards"], inputs: ["listCards g1 o limit=50", "updateCard g1 c1 x", "listCards g1 o limit=50"], error: .gone, cards: [dom], query: "o"
    ),
    CardsCase(
        name: "an edit after a removal from the group shows no list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula]))))],
            updateCard: [.forbidden(.init(body: .json(.init(message: "not a member of this group"))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            try await cards.update("c1", .init(pl: "x"))
        },
        calls: ["getMe", "listCards", "updateCard", "getMe"], inputs: ["listCards g1 o limit=50", "updateCard g1 c1 x"], error: nil, cards: nil, query: ""
    ),
    CardsCase(
        name: "a failed edit keeps the list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula]))))],
            updateCard: [.internalServerError(.init(body: .json(.init(message: "internal error"))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            try await cards.update("c1", .init(pl: "x"))
        },
        calls: ["getMe", "listCards", "updateCard"], inputs: ["listCards g1 o limit=50", "updateCard g1 c1 x"], error: .unexpected, cards: [cebula], query: "o"
    ),
    CardsCase(
        name: "an archive loads the list again",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula, dom])))), .ok(.init(body: .json(.init(cards: [dom]))))],
            archiveCard: [.noContent(.init())]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            try await cards.archive("c1")
        },
        calls: ["getMe", "listCards", "archiveCard", "listCards"], inputs: ["listCards g1 o limit=50", "archiveCard g1 c1", "listCards g1 o limit=50"], error: nil, cards: [dom], query: "o"
    ),
    CardsCase(
        name: "a failed reload after an archive is no error",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula, dom])))), .internalServerError(.init(body: .json(.init(message: "internal error"))))],
            archiveCard: [.noContent(.init())]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            try await cards.archive("c1")
        },
        calls: ["getMe", "listCards", "archiveCard", "listCards"], inputs: ["listCards g1 o limit=50", "archiveCard g1 c1", "listCards g1 o limit=50"], error: nil, cards: [cebula, dom], query: "o"
    ),
    CardsCase(
        name: "an archive of an archived card is no error",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula, dom])))), .ok(.init(body: .json(.init(cards: [dom]))))],
            archiveCard: [.notFound(.init(body: .json(.init(message: "card not found"))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            try await cards.archive("c1")
        },
        calls: ["getMe", "listCards", "archiveCard", "listCards"], inputs: ["listCards g1 o limit=50", "archiveCard g1 c1", "listCards g1 o limit=50"], error: nil, cards: [dom], query: "o"
    ),
    CardsCase(
        name: "an archive after a removal from the group shows no list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula]))))],
            archiveCard: [.forbidden(.init(body: .json(.init(message: "not a member of this group"))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            try await cards.archive("c1")
        },
        calls: ["getMe", "listCards", "archiveCard", "getMe"], inputs: ["listCards g1 o limit=50", "archiveCard g1 c1"], error: nil, cards: nil, query: ""
    ),
    CardsCase(
        name: "a failed archive keeps the list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula, dom]))))],
            archiveCard: [.internalServerError(.init(body: .json(.init(message: "internal error"))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            try await cards.archive("c1")
        },
        calls: ["getMe", "listCards", "archiveCard"], inputs: ["listCards g1 o limit=50", "archiveCard g1 c1"], error: .unexpected, cards: [cebula, dom], query: "o"
    ),
    CardsCase(
        name: "a new card loads the list again with the search text",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createCard: [.created(.init(body: .json(dom)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula])))), .ok(.init(body: .json(.init(cards: [cebula, dom]))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            _ = try await cards.create(CardFields(dom).create)
        },
        calls: ["getMe", "listCards", "createCard", "listCards"], inputs: ["listCards g1 o limit=50", "createCard g1 Dom", "listCards g1 o limit=50"], error: nil, cards: [cebula, dom], query: "o"
    ),
    CardsCase(
        name: "a new card before the first load loads nothing",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], createCard: [.created(.init(body: .json(dom)))]),
        action: { cards, _ in _ = try await cards.create(CardFields(dom).create) },
        calls: ["getMe", "createCard"], inputs: ["createCard g1 Dom"], error: nil, cards: nil, query: ""
    ),
    CardsCase(
        name: "a failed reload after a new card is no error",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createCard: [.created(.init(body: .json(dom)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula])))), .internalServerError(.init(body: .json(.init(message: "internal error"))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "o")
            _ = try await cards.create(CardFields(dom).create)
        },
        calls: ["getMe", "listCards", "createCard", "listCards"], inputs: ["listCards g1 o limit=50", "createCard g1 Dom", "listCards g1 o limit=50"], error: nil, cards: [cebula], query: "o"
    ),
    CardsCase(
        name: "a new card that the server refuses",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createCard: [.badRequest(.init(body: .json(.init(message: "pl must have 1 to 200 characters"))))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula]))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "")
            _ = try await cards.create(CardFields(dom).create)
        },
        calls: ["getMe", "listCards", "createCard"], inputs: ["listCards g1 - limit=50", "createCard g1 Dom"], error: .rejected, cards: [cebula], query: ""
    ),
    CardsCase(
        name: "a new card after a removal from the group shows no list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            createCard: [.forbidden(.init(body: .json(.init(message: "not a member of this group"))))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula]))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "")
            _ = try await cards.create(CardFields(dom).create)
        },
        calls: ["getMe", "listCards", "createCard", "getMe"], inputs: ["listCards g1 - limit=50", "createCard g1 Dom"], error: nil, cards: nil, query: ""
    ),
    CardsCase(
        name: "a failed create keeps the list",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            createCard: [.internalServerError(.init(body: .json(.init(message: "internal error"))))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula]))))]
        ),
        action: { cards, _ in
            try await cards.load(query: "")
            _ = try await cards.create(CardFields(dom).create)
        },
        calls: ["getMe", "listCards", "createCard"], inputs: ["listCards g1 - limit=50", "createCard g1 Dom"], error: .unexpected, cards: [cebula], query: ""
    ),
]

@MainActor
@Test(arguments: cardsCases)
func cards(_ c: CardsCase) async throws {
    let api = FakeAPI(c.answers)
    let profile = Profile(api: api)
    try await profile.load()
    let cards = Cards(api: api, profile: profile)

    var thrown: CardError?
    do {
        try await c.action(cards, profile)
    } catch let error as CardError {
        thrown = error
    }

    #expect(thrown == c.error)
    #expect(api.calls == c.calls)
    #expect(api.inputs == c.inputs)
    #expect(cards.cards == c.cards)
    #expect(cards.query == c.query)
    #expect(cards.next == c.next)
}

struct SimilarCase: Sendable, CustomTestStringConvertible {
    let name: String
    let answers: FakeAPI.Answers
    let before: @Sendable @MainActor (Cards) async throws -> Void
    let text: String
    var kind: Components.Schemas.CardKind = .translation
    let calls: [String]
    let inputs: [String]
    let error: CardError?
    let result: [Components.Schemas.Card]?
    let cards: [Components.Schemas.Card]?
    let query: String

    var testDescription: String { name }
}

let similarCases: [SimilarCase] = [
    SimilarCase(
        name: "the first 5 translation cards of the answer",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula, rule, dom, luk, slowo, zaba, zamek]))))]
        ),
        before: { _ in },
        text: "o",
        calls: ["getMe", "listCards"], inputs: ["listCards g1 o kind=translation limit=5"], error: nil, result: [cebula, dom, luk, slowo, zaba], cards: nil, query: ""
    ),
    SimilarCase(
        name: "similar idiom search sends kind idiom and keeps only idioms",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [dom, idiom]))))]
        ),
        before: { _ in },
        text: "prosto",
        kind: .idiom,
        calls: ["getMe", "listCards"], inputs: ["listCards g1 prosto kind=idiom limit=5"], error: nil, result: [idiom], cards: nil, query: ""
    ),
    SimilarCase(
        name: "a search sends the trimmed text",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], listCards: [.ok(.init(body: .json(.init(cards: [dom]))))]),
        before: { _ in },
        text: " dom \n",
        calls: ["getMe", "listCards"], inputs: ["listCards g1 dom kind=translation limit=5"], error: nil, result: [dom], cards: nil, query: ""
    ),
    SimilarCase(
        name: "a search keeps the list of Słówka",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula])))), .ok(.init(body: .json(.init(cards: [dom]))))]
        ),
        before: { try await $0.load(query: "ceb") },
        text: "dom",
        calls: ["getMe", "listCards", "listCards"], inputs: ["listCards g1 ceb limit=50", "listCards g1 dom kind=translation limit=5"], error: nil, result: [dom], cards: [cebula], query: "ceb"
    ),
    SimilarCase(
        name: "a failed search throws",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: [cebula])))),
                .internalServerError(.init(body: .json(.init(message: "internal error")))),
            ]
        ),
        before: { try await $0.load(query: "ceb") },
        text: "dom",
        calls: ["getMe", "listCards", "listCards"], inputs: ["listCards g1 ceb limit=50", "listCards g1 dom kind=translation limit=5"], error: .unexpected, result: nil, cards: [cebula], query: "ceb"
    ),
    SimilarCase(
        name: "a search after a removal from the group",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: [cebula])))),
                .forbidden(.init(body: .json(.init(message: "not a member of this group")))),
            ]
        ),
        before: { try await $0.load(query: "ceb") },
        text: "dom",
        calls: ["getMe", "listCards", "listCards", "getMe"], inputs: ["listCards g1 ceb limit=50", "listCards g1 dom kind=translation limit=5"], error: nil, result: [], cards: nil, query: ""
    ),
    SimilarCase(
        name: "a search with no group makes no call",
        answers: .init(getMe: [.ok(.init(body: .json(alone)))]),
        before: { _ in },
        text: "dom",
        calls: ["getMe"], inputs: [], error: nil, result: [], cards: nil, query: ""
    ),
]

@MainActor
@Test(arguments: similarCases)
func similar(_ c: SimilarCase) async throws {
    let api = FakeAPI(c.answers)
    let profile = Profile(api: api)
    try await profile.load()
    let cards = Cards(api: api, profile: profile)
    try await c.before(cards)

    var result: [Components.Schemas.Card]?
    var thrown: CardError?
    do {
        result = try await cards.similar(to: c.text, kind: c.kind)
    } catch let error as CardError {
        thrown = error
    }

    #expect(thrown == c.error)
    #expect(result == c.result)
    #expect(api.calls == c.calls)
    #expect(api.inputs == c.inputs)
    #expect(cards.cards == c.cards)
    #expect(cards.query == c.query)
}

struct CreateResultCase: Sendable, CustomTestStringConvertible {
    let name: String
    let answers: FakeAPI.Answers
    let result: Components.Schemas.Card?

    var testDescription: String { name }
}

let createResultCases: [CreateResultCase] = [
    CreateResultCase(
        name: "the new card is the result",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], createCard: [.created(.init(body: .json(dom)))]),
        result: dom
    ),
    CreateResultCase(
        name: "a removal from the group gives no card",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            createCard: [.forbidden(.init(body: .json(.init(message: "not a member of this group"))))]
        ),
        result: nil
    ),
]

@MainActor
@Test(arguments: createResultCases)
func createResult(_ c: CreateResultCase) async throws {
    let api = FakeAPI(c.answers)
    let profile = Profile(api: api)
    try await profile.load()
    let cards = Cards(api: api, profile: profile)

    #expect(try await cards.create(CardFields(dom).create) == c.result)
}

struct UpdateResultCase: Sendable, CustomTestStringConvertible {
    let name: String
    let answers: FakeAPI.Answers
    let result: Components.Schemas.Card?

    var testDescription: String { name }
}

let updateResultCases: [UpdateResultCase] = [
    UpdateResultCase(
        name: "the updated card is the result",
        answers: .init(getMe: [.ok(.init(body: .json(grouped)))], updateCard: [.ok(.init(body: .json(dom)))]),
        result: dom
    ),
    UpdateResultCase(
        name: "a removal from the group gives no card",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            updateCard: [.forbidden(.init(body: .json(.init(message: "not a member of this group"))))]
        ),
        result: nil
    ),
]

@MainActor
@Test(arguments: updateResultCases)
func updateResult(_ c: UpdateResultCase) async throws {
    let api = FakeAPI(c.answers)
    let profile = Profile(api: api)
    try await profile.load()
    let cards = Cards(api: api, profile: profile)

    #expect(try await cards.update("c2", .init(alternativesPl: ["Domek", "Chata"])) == c.result)
}

struct SynonymProposalsCase: Sendable, CustomTestStringConvertible {
    let name: String
    let answers: FakeAPI.Answers
    let fields: CardFields
    let calls: [String]
    let inputs: [String]
    let result: [SynonymProposal]

    var testDescription: String { name }
}

let synonymProposalsCases: [SynonymProposalsCase] = [
    SynonymProposalsCase(
        name: "queries both pl and ru, deduplicates matches, and skips grammar or unrelated prefix hits",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCardsByQuery: [
                "Chata": [.ok(.init(body: .json(.init(cards: [rule, zamek]))))],
                "Дом": [.ok(.init(body: .json(.init(cards: [dom, cebula]))))],
            ]
        ),
        fields: CardFields(.init(pl: "Chata", ru: "Дом", examplePl: "p", exampleRu: "r", meaningRu: "m")),
        calls: ["getMe", "listCards", "listCards"],
        inputs: ["listCards g1 Chata kind=translation limit=50", "listCards g1 Дом kind=translation limit=50"],
        result: [
            SynonymProposal(card: dom, outcome: .add(pl: ["Chata"], ru: [], update: .init(alternativesPl: ["Domek", "Chata"]))),
        ]
    ),
    SynonymProposalsCase(
        name: "idiom draft queries kind idiom and proposes merge only with idiom cards",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCardsByQuery: [
                "Bez owijania w bawełnę": [.ok(.init(body: .json(.init(cards: [dom]))))],
                "Откровенно": [.ok(.init(body: .json(.init(cards: [idiom]))))],
            ]
        ),
        fields: CardFields(.init(pl: "Bez owijania w bawełnę", ru: "Откровенно", examplePl: "p", exampleRu: "r", meaningRu: "m", kind: .idiom)),
        calls: ["getMe", "listCards", "listCards"],
        inputs: ["listCards g1 Bez owijania w bawełnę kind=idiom limit=50", "listCards g1 Откровенно kind=idiom limit=50"],
        result: [
            SynonymProposal(card: idiom, outcome: .add(pl: ["Bez owijania w bawełnę"], ru: [], update: .init(alternativesPl: ["Bez ogródek", "Bez owijania w bawełnę"]))),
        ]
    ),
    SynonymProposalsCase(
        name: "a duplicate returned by both pl and ru searches appears once",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCardsByQuery: [
                "Dom": [.ok(.init(body: .json(.init(cards: [dom]))))],
                "Дом": [.ok(.init(body: .json(.init(cards: [dom]))))],
            ]
        ),
        fields: CardFields(dom),
        calls: ["getMe", "listCards", "listCards"],
        inputs: ["listCards g1 Dom kind=translation limit=50", "listCards g1 Дом kind=translation limit=50"],
        result: [SynonymProposal(card: dom, outcome: .alreadyPresent)]
    ),
    SynonymProposalsCase(
        name: "a forbidden search drops the group once and returns no proposals",
        answers: .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            listCardsByQuery: [
                "Dom": [.forbidden(.init(body: .json(.init(message: "not a member of this group"))))],
                "Дом": [.forbidden(.init(body: .json(.init(message: "not a member of this group"))))],
            ]
        ),
        fields: CardFields(dom),
        calls: ["getMe", "listCards", "listCards", "getMe"],
        inputs: ["listCards g1 Dom kind=translation limit=50", "listCards g1 Дом kind=translation limit=50"],
        result: []
    ),
]

@MainActor
@Test(arguments: synonymProposalsCases)
func synonymProposals(_ c: SynonymProposalsCase) async throws {
    let api = FakeAPI(c.answers)
    let profile = Profile(api: api)
    try await profile.load()
    let cards = Cards(api: api, profile: profile)

    let got = try await cards.synonymCandidates(pl: c.fields.pl, ru: c.fields.ru, kind: c.fields.kind)
        .compactMap { c.fields.synonymProposal(for: $0) }
        .prefix(5)

    #expect(Array(got) == c.result)
    #expect(api.calls.sorted() == c.calls.sorted())
    #expect(Set(api.inputs) == Set(c.inputs))
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func synonymProposalsRunsPolishAndRussianQueriesConcurrently() async throws {
    let barrier = ConcurrencyBarrier()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCardsByQuery: [
                "Chata": [.ok(.init(body: .json(.init(cards: [rule]))))],
                "Дом": [.ok(.init(body: .json(.init(cards: [dom]))))],
            ]
        ),
        holdListCards: { _ in await barrier.arrive() }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let cards = Cards(api: api, profile: profile)
    let fields = CardFields(.init(pl: "Chata", ru: "Дом", examplePl: "p", exampleRu: "r", meaningRu: "m"))

    let got = try await cards.synonymCandidates(pl: fields.pl, ru: fields.ru, kind: fields.kind)
        .compactMap { fields.synonymProposal(for: $0) }
        .prefix(5)

    #expect(Array(got) == [
        SynonymProposal(card: dom, outcome: .add(pl: ["Chata"], ru: [], update: .init(alternativesPl: ["Domek", "Chata"]))),
    ])
    #expect(Set(api.inputs) == [
        "listCards g1 Chata kind=translation limit=50",
        "listCards g1 Дом kind=translation limit=50",
    ])
}

struct DroppedAnswerCase: Sendable, CustomTestStringConvertible {
    let name: String
    let first: String
    let between: @Sendable @MainActor (Profile) async throws -> Void
    let second: String
    let inputs: [String]

    var testDescription: String { name }
}

@MainActor
@Test(.timeLimit(.minutes(1)), arguments: [
    DroppedAnswerCase(name: "another search text", first: "c", between: { _ in }, second: "do", inputs: ["listCards g1 c limit=50", "listCards g1 do limit=50"]),
    DroppedAnswerCase(name: "another group", first: "", between: { try await $0.load() }, second: "", inputs: ["listCards g1 - limit=50", "listCards g2 - limit=50"]),
])
func anOlderAnswerIsDropped(_ c: DroppedAnswerCase) async throws {
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (signal, release) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(inG2)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula])))), .ok(.init(body: .json(.init(cards: [dom]))))]
        ),
        holdListCards: { call in
            guard call == 1 else { return }
            markEntered.yield()
            markEntered.finish()
            for await _ in signal {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let cards = Cards(api: api, profile: profile)

    let first = Task { try await cards.load(query: c.first) }
    for await _ in entered { break }
    try await c.between(profile)
    try await cards.load(query: c.second)
    release.finish()
    try await first.value

    #expect(api.inputs == c.inputs)
    #expect(cards.cards == [dom])
}

struct DroppedPageCase: Sendable, CustomTestStringConvertible {
    let name: String
    let listCards: [Operations.ListCards.Output]
    let second: String
    let inputs: [String]
    let cards: [Components.Schemas.Card]
    let query: String
    let next: String?

    var testDescription: String { name }
}

let droppedPageCases: [DroppedPageCase] = [
    DroppedPageCase(
        name: "a page after a new search text is dropped",
        // The new search ends with the same next value, so only the check of the search text drops the page.
        listCards: [
            .ok(.init(body: .json(.init(cards: [cebula], next: "k1")))),
            .ok(.init(body: .json(.init(cards: [zaba])))),
            .ok(.init(body: .json(.init(cards: [dom], next: "k1")))),
        ],
        second: "do",
        inputs: ["listCards g1 - limit=50", "listCards g1 - limit=50 after=k1", "listCards g1 do limit=50"], cards: [dom], query: "do", next: "k1"
    ),
    DroppedPageCase(
        name: "a page after a reload with another next value is dropped",
        listCards: [
            .ok(.init(body: .json(.init(cards: [cebula], next: "k1")))),
            .ok(.init(body: .json(.init(cards: [zaba])))),
            .ok(.init(body: .json(.init(cards: [cebula, dom], next: "k2")))),
        ],
        second: "",
        inputs: ["listCards g1 - limit=50", "listCards g1 - limit=50 after=k1", "listCards g1 - limit=50"], cards: [cebula, dom], query: "", next: "k2"
    ),
]

@MainActor
@Test(.timeLimit(.minutes(1)), arguments: droppedPageCases)
func anOlderPageIsDropped(_ c: DroppedPageCase) async throws {
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (signal, release) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(getMe: [.ok(.init(body: .json(grouped)))], listCards: c.listCards),
        holdListCards: { call in
            guard call == 2 else { return }
            markEntered.yield()
            markEntered.finish()
            for await _ in signal {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let cards = Cards(api: api, profile: profile)

    try await cards.load(query: "")
    let more = Task { try await cards.loadMore() }
    for await _ in entered { break }
    try await cards.load(query: c.second)
    release.finish()
    try await more.value

    #expect(api.inputs == c.inputs)
    #expect(cards.cards == c.cards)
    #expect(cards.query == c.query)
    #expect(cards.next == c.next)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func aSearchOfSimilarCardsKeepsTheAnswerOfARunningLoad() async throws {
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (signal, release) = AsyncStream<Void>.makeStream()
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [.ok(.init(body: .json(.init(cards: [cebula])))), .ok(.init(body: .json(.init(cards: [dom]))))]
        ),
        holdListCards: { call in
            guard call == 1 else { return }
            markEntered.yield()
            markEntered.finish()
            for await _ in signal {}
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let cards = Cards(api: api, profile: profile)

    let first = Task { try await cards.load(query: "ceb") }
    for await _ in entered { break }
    let result = try await cards.similar(to: "dom")
    release.finish()
    try await first.value

    #expect(result == [dom])
    #expect(api.inputs == ["listCards g1 ceb limit=50", "listCards g1 dom kind=translation limit=5"])
    #expect(cards.cards == [cebula])
    #expect(cards.query == "ceb")
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func loadMoreDropsStalePageWithSameCursorAfterReload() async throws {
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (release, markRelease) = AsyncStream.makeStream(of: Void.self)
    defer { markRelease.finish() }
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped)))],
            listCards: [
                .ok(.init(body: .json(.init(cards: [cebula], next: "k1")))),
                .ok(.init(body: .json(.init(cards: [zaba])))),
                .ok(.init(body: .json(.init(cards: [dom], next: "k1")))),
            ]
        ),
        holdListCards: { call in
            guard call == 2 else { return }
            markEntered.yield()
            markEntered.finish()
            for await _ in release { break }
        }
    )
    let profile = Profile(api: api)
    try await profile.load()
    let cards = Cards(api: api, profile: profile)

    try await cards.load(query: "")
    let staleMore = Task { try await cards.loadMore() }
    for await _ in entered { break }
    try await cards.load(query: "")
    markRelease.yield()
    markRelease.finish()
    try await staleMore.value

    #expect(cards.cards == [dom])
    #expect(cards.next == "k1")
}
