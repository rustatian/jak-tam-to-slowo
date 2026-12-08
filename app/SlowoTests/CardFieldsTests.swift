import Testing

@testable import Slowo

@Test func fieldsOfACard() {
    var card = dom
    card.alternativesPl = ["Domek", "Chata"]
    let fields = CardFields(card)

    #expect(fields.pl == "Dom")
    #expect(fields.ru == "Дом")
    #expect(fields.meaningRu == "здание")
    #expect(fields.examplePl == "To jest dom.")
    #expect(fields.exampleRu == "Это дом.")
    #expect(fields.alternativesPl == "Domek\nChata")
    #expect(fields.alternativesRu == "")
}

let domDraft = Components.Schemas.CardCreate(pl: "Dom", ru: "Дом", examplePl: "To jest dom.", exampleRu: "Это дом.", meaningRu: "здание")

struct DraftFieldsCase: Sendable, CustomTestStringConvertible {
    let name: String
    let draft: Components.Schemas.CardCreate
    let alternativesPl: String
    let alternativesRu: String

    var testDescription: String { name }
}

let draftFieldsCases: [DraftFieldsCase] = [
    DraftFieldsCase(name: "a draft with no lists has empty lists", draft: domDraft, alternativesPl: "", alternativesRu: ""),
    DraftFieldsCase(
        name: "the terms of a draft are lines",
        draft: .init(
            pl: "Dom", ru: "Дом", examplePl: "To jest dom.", exampleRu: "Это дом.", meaningRu: "здание",
            alternativesPl: ["Domek", "Chata"], alternativesRu: ["Домик"]
        ),
        alternativesPl: "Domek\nChata", alternativesRu: "Домик"
    ),
]

@Test(arguments: draftFieldsCases)
func fieldsOfADraft(_ c: DraftFieldsCase) {
    let fields = CardFields(c.draft)

    #expect(fields.pl == "Dom")
    #expect(fields.ru == "Дом")
    #expect(fields.meaningRu == "здание")
    #expect(fields.examplePl == "To jest dom.")
    #expect(fields.exampleRu == "Это дом.")
    #expect(fields.alternativesPl == c.alternativesPl)
    #expect(fields.alternativesRu == c.alternativesRu)
}

struct CardValidCase: Sendable, CustomTestStringConvertible {
    let name: String
    let change: @Sendable (inout CardFields) -> Void
    let valid: Bool

    var testDescription: String { name }
}

let validCases: [CardValidCase] = [
    CardValidCase(name: "the base card is valid", change: { _ in }, valid: true),
    CardValidCase(name: "a blank Polish term", change: { $0.pl = "  " }, valid: false),
    CardValidCase(name: "an empty Russian term", change: { $0.ru = "" }, valid: false),
    CardValidCase(name: "a meaning of a line break", change: { $0.meaningRu = " \n" }, valid: false),
    CardValidCase(name: "an empty Polish example", change: { $0.examplePl = "" }, valid: false),
    CardValidCase(name: "an empty Russian example", change: { $0.exampleRu = "" }, valid: false),
    CardValidCase(name: "200 letters of a term pass", change: { $0.pl = String(repeating: "ż", count: 200) }, valid: true),
    CardValidCase(name: "201 letters of a term are refused", change: { $0.pl = String(repeating: "ż", count: 201) }, valid: false),
    CardValidCase(name: "201 letters of the Russian term are refused", change: { $0.ru = String(repeating: "я", count: 201) }, valid: false),
    CardValidCase(name: "200 letters of a meaning pass", change: { $0.meaningRu = String(repeating: "я", count: 200) }, valid: true),
    CardValidCase(name: "spaces at the ends do not count", change: { $0.ru = " " + String(repeating: "я", count: 200) + " " }, valid: true),
    CardValidCase(name: "a letter of two UTF-16 units counts one time", change: { $0.ru = String(repeating: "\u{1D538}", count: 200) }, valid: true),
    CardValidCase(name: "a combining mark counts as a code point", change: { $0.meaningRu = String(repeating: "e\u{0301}", count: 101) }, valid: false),
    CardValidCase(name: "500 letters of the Polish example pass", change: { $0.examplePl = String(repeating: "a", count: 500) }, valid: true),
    CardValidCase(name: "501 letters of the Polish example are refused", change: { $0.examplePl = String(repeating: "a", count: 501) }, valid: false),
    CardValidCase(name: "500 letters of the Russian example pass", change: { $0.exampleRu = String(repeating: "я", count: 500) }, valid: true),
    CardValidCase(name: "501 letters of the Russian example are refused", change: { $0.exampleRu = String(repeating: "я", count: 501) }, valid: false),
    CardValidCase(name: "8 terms pass", change: { $0.alternativesPl = "a1\na2\na3\na4\na5\na6\na7\na8" }, valid: true),
    CardValidCase(name: "9 terms are refused", change: { $0.alternativesRu = "a1\na2\na3\na4\na5\na6\na7\na8\na9" }, valid: false),
    CardValidCase(name: "9 Polish terms are refused", change: { $0.alternativesPl = "a1\na2\na3\na4\na5\na6\na7\na8\na9" }, valid: false),
    CardValidCase(name: "blank lines are no terms", change: { $0.alternativesPl = "\na1\n\na2\n\na3\n\na4\n\na5\n\na6\n\na7\n\na8\n   " }, valid: true),
    CardValidCase(name: "a term of 201 letters is refused", change: { $0.alternativesRu = String(repeating: "a", count: 201) }, valid: false),
    CardValidCase(name: "a term with an inner line break is refused", change: { $0.pl = "Dom\nKot" }, valid: false),
    CardValidCase(name: "a term with a control character is refused", change: { $0.ru = "Дом\u{0007}" }, valid: false),
    CardValidCase(name: "a term with a bidi override is refused", change: { $0.meaningRu = "дом\u{202E}" }, valid: false),
    CardValidCase(name: "a two-word Polish reflexive verb passes", change: { $0.pl = "Angażować się" }, valid: true),
    CardValidCase(name: "a two-word compound term passes", change: { $0.pl = "Kwas foliowy" }, valid: true),
    CardValidCase(name: "a three-word Polish phrase is refused", change: { $0.pl = "Nie podejmuję się" }, valid: false),
    CardValidCase(name: "a multi-word Polish idiom passes when kind is idiom", change: { $0.kind = .idiom; $0.pl = "Gdzie diabeł mówi dobranoc" }, valid: true),
    CardValidCase(name: "a multi-word Russian translation passes", change: { $0.ru = "Контрольная на листочке" }, valid: true),
]

@Test(arguments: validCases)
func cardFieldsRule(_ c: CardValidCase) {
    var fields = CardFields(dom)
    c.change(&fields)

    #expect(fields.isValid == c.valid)
}

@Test func idiomFieldsCreateAndSynonymProposals() {
    let idiomCard = Components.Schemas.Card(
        id: "i1", kind: .idiom, pl: "Prosto z mostu", ru: "Прямо, без обиняков",
        examplePl: "Powiedział mi prosto z mostu.", exampleRu: "Он сказал мне прямо.",
        meaningRu: "откровенно", alternativesPl: ["Bez ogródek"], alternativesRu: ["Откровенно"]
    )
    let draft = Components.Schemas.CardCreate(
        pl: "Bez owijania w bawełnę", ru: "Прямо, без обиняков",
        examplePl: "Powiedział bez owijania w bawełnę.", exampleRu: "Он сказал прямо.",
        meaningRu: "откровенно", alternativesPl: [], alternativesRu: [], kind: .idiom
    )
    let fields = CardFields(draft)
    #expect(fields.kind == .idiom)
    #expect(fields.isValid)
    #expect(fields.create.kind == .idiom)
    #expect(fields.synonymProposal(for: dom) == nil)
    guard let proposal = fields.synonymProposal(for: idiomCard) else {
        Issue.record("expected synonym proposal for matching idiom card")
        return
    }
    if case let .add(pl, ru, _) = proposal.outcome {
        #expect(pl == ["Bez owijania w bawełnę"])
        #expect(ru.isEmpty)
    } else {
        Issue.record("expected .add outcome")
    }
}

struct CardChangeCase: Sendable, CustomTestStringConvertible {
    let name: String
    let change: @Sendable (inout CardFields) -> Void
    let update: Components.Schemas.CardUpdate?

    var testDescription: String { name }
}

let changeCases: [CardChangeCase] = [
    CardChangeCase(name: "no change gives no update", change: { _ in }, update: nil),
    CardChangeCase(name: "spaces at the ends give no update", change: { $0.pl = " Dom " }, update: nil),
    CardChangeCase(name: "blank lines in a list give no update", change: { $0.alternativesPl = "\nDomek\n\n" }, update: nil),
    CardChangeCase(name: "one changed text", change: { $0.pl = "Domek" }, update: .init(pl: "Domek")),
    CardChangeCase(name: "a changed text is trimmed", change: { $0.examplePl = " To mój dom. " }, update: .init(examplePl: "To mój dom.")),
    CardChangeCase(name: "a changed Russian example", change: { $0.exampleRu = "Это мой дом." }, update: .init(exampleRu: "Это мой дом.")),
    CardChangeCase(
        name: "two changed texts",
        change: {
            $0.ru = "Домик"
            $0.meaningRu = "маленький дом"
        },
        update: .init(ru: "Домик", meaningRu: "маленький дом")
    ),
    CardChangeCase(name: "a new term in a list", change: { $0.alternativesPl = "Domek\n Chata " }, update: .init(alternativesPl: ["Domek", "Chata"])),
    CardChangeCase(name: "a line end of two characters ends a term", change: { $0.alternativesPl = "Domek\r\nChata" }, update: .init(alternativesPl: ["Domek", "Chata"])),
    CardChangeCase(name: "a first term in an empty list", change: { $0.alternativesRu = "Домик" }, update: .init(alternativesRu: ["Домик"])),
    CardChangeCase(name: "a list that is now empty", change: { $0.alternativesPl = "" }, update: .init(alternativesPl: [])),
]

@Test(arguments: changeCases)
func cardFieldsChange(_ c: CardChangeCase) {
    let base = CardFields(dom)
    var fields = base
    c.change(&fields)

    #expect(fields.changes(from: base) == c.update)
}

struct CardCreateCase: Sendable, CustomTestStringConvertible {
    let name: String
    let change: @Sendable (inout CardFields) -> Void
    let create: Components.Schemas.CardCreate

    var testDescription: String { name }
}

let createCases: [CardCreateCase] = [
    CardCreateCase(
        name: "the texts and the terms of the fields",
        change: { _ in },
        create: .init(pl: "Dom", ru: "Дом", examplePl: "To jest dom.", exampleRu: "Это дом.", meaningRu: "здание", alternativesPl: ["Domek"], alternativesRu: [])
    ),
    CardCreateCase(
        name: "the texts are trimmed",
        change: {
            $0.pl = " Dom "
            $0.exampleRu = "Это дом.\n"
        },
        create: .init(pl: "Dom", ru: "Дом", examplePl: "To jest dom.", exampleRu: "Это дом.", meaningRu: "здание", alternativesPl: ["Domek"], alternativesRu: [])
    ),
    CardCreateCase(
        name: "blank lines are no terms",
        change: { $0.alternativesPl = "\nDomek\n\n Chata " },
        create: .init(pl: "Dom", ru: "Дом", examplePl: "To jest dom.", exampleRu: "Это дом.", meaningRu: "здание", alternativesPl: ["Domek", "Chata"], alternativesRu: [])
    ),
]

@Test(arguments: createCases)
func cardFieldsCreate(_ c: CardCreateCase) {
    var fields = CardFields(dom)
    c.change(&fields)

    #expect(fields.create == c.create)
}

struct FitsWordCase: Sendable, CustomTestStringConvertible {
    let name: String
    let text: String
    let valid: Bool

    var testDescription: String { name }
}

let fitsWordCases: [FitsWordCase] = [
    FitsWordCase(name: "a single word passes", text: "Sztama", valid: true),
    FitsWordCase(name: "a Polish reflexive verb passes", text: "  Angażować się  ", valid: true),
    FitsWordCase(name: "a two-word compound term passes", text: "Kwas foliowy", valid: true),
    FitsWordCase(name: "two words with extra inner space pass", text: "Kwas   foliowy", valid: true),
    FitsWordCase(name: "three words are refused", text: "Nie podejmuję się", valid: false),
    FitsWordCase(name: "an idiom is refused", text: "Być w czarnej dupie", valid: false),
    FitsWordCase(name: "a blank text is refused", text: "   ", valid: false),
    FitsWordCase(name: "201 letters are refused", text: String(repeating: "ż", count: 201), valid: false),
]

@Test(arguments: fitsWordCases)
func fitsWordRule(_ c: FitsWordCase) {
    #expect(fitsWord(c.text, 200) == c.valid)
}

struct SynonymProposalCase: Sendable, CustomTestStringConvertible {
    let name: String
    let draft: CardFields
    let existing: Components.Schemas.Card
    let want: SynonymProposal.Outcome?

    var testDescription: String { name }
}

let fullAlternativesCard = Components.Schemas.Card(
    id: "c-full", kind: .translation, pl: "Dom", ru: "Дом", examplePl: "To jest dom.", exampleRu: "Это дом.", meaningRu: "здание",
    alternativesPl: ["a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8"], alternativesRu: []
)

let synExistingCard = Components.Schemas.Card(
    id: "c-syn", kind: .translation, pl: "Bierny", ru: "Пассивный", examplePl: "On jest bierny.", exampleRu: "Он пассивен.", meaningRu: "пассивный",
    alternativesPl: ["Obojętny"], alternativesRu: ["Бездеятельный"]
)

let synonymProposalCases: [SynonymProposalCase] = [
    SynonymProposalCase(
        name: "same Russian translation proposes adding Polish synonym",
        draft: CardFields(.init(pl: "Pasywny", ru: "Пассивный", examplePl: "p", exampleRu: "r", meaningRu: "m")),
        existing: synExistingCard,
        want: .add(pl: ["Pasywny"], ru: [], update: .init(alternativesPl: ["Obojętny", "Pasywny"]))
    ),
    SynonymProposalCase(
        name: "same Polish word with new Russian meaning proposes adding Russian synonym",
        draft: CardFields(.init(pl: "bierny", ru: "Инертный", examplePl: "p", exampleRu: "r", meaningRu: "m")),
        existing: synExistingCard,
        want: .add(pl: [], ru: ["Инертный"], update: .init(alternativesRu: ["Бездеятельный", "Инертный"]))
    ),
    SynonymProposalCase(
        name: "matching Polish alternative without diacritics adds missing Russian term",
        draft: CardFields(.init(pl: "Obojetny", ru: "Равнодушный", examplePl: "p", exampleRu: "r", meaningRu: "m")),
        existing: synExistingCard,
        want: .add(pl: [], ru: ["Равнодушный"], update: .init(alternativesRu: ["Бездеятельный", "Равнодушный"]))
    ),
    SynonymProposalCase(
        name: "draft alternative matching existing pl adds both new primary terms",
        draft: CardFields(.init(pl: "Apatyczny", ru: "Апатичный", examplePl: "p", exampleRu: "r", meaningRu: "m", alternativesPl: ["Bierny"])),
        existing: synExistingCard,
        want: .add(pl: ["Apatyczny"], ru: ["Апатичный"], update: .init(alternativesPl: ["Obojętny", "Apatyczny"], alternativesRu: ["Бездеятельный", "Апатичный"]))
    ),
    SynonymProposalCase(
        name: "exact duplicate reports already present",
        draft: CardFields(.init(pl: "Bierny", ru: "Пассивный", examplePl: "p", exampleRu: "r", meaningRu: "m")),
        existing: synExistingCard,
        want: .alreadyPresent
    ),
    SynonymProposalCase(
        name: "ё and е count as already present",
        draft: CardFields(.init(pl: "Jeż", ru: "Еж", examplePl: "p", exampleRu: "r", meaningRu: "m")),
        existing: .init(id: "c-jez", kind: .translation, pl: "Jeż", ru: "Ёж", examplePl: "p", exampleRu: "r", meaningRu: "m", alternativesPl: [], alternativesRu: []),
        want: .alreadyPresent
    ),
    SynonymProposalCase(
        name: "8 existing alternatives on the target side reports full",
        draft: CardFields(.init(pl: "Chata", ru: "Дом", examplePl: "p", exampleRu: "r", meaningRu: "m")),
        existing: fullAlternativesCard,
        want: .full
    ),
    SynonymProposalCase(
        name: "a grammar card gives no proposal",
        draft: CardFields(dom),
        existing: rule,
        want: nil
    ),
    SynonymProposalCase(
        name: "an unrelated card gives no proposal",
        draft: CardFields(cebula),
        existing: dom,
        want: nil
    ),
]

@Test(arguments: synonymProposalCases)
func synonymProposalRule(_ c: SynonymProposalCase) {
    #expect(c.draft.synonymProposal(for: c.existing)?.outcome == c.want)
}

struct SingleLineCase: Sendable, CustomTestStringConvertible {
    let name: String
    let input: String
    let expected: String

    var testDescription: String { name }
}

let singleLineCases: [SingleLineCase] = [
    SingleLineCase(name: "plain text stays unchanged", input: "To jest dom.", expected: "To jest dom."),
    SingleLineCase(name: "LF becomes a space", input: "To\njest dom.", expected: "To jest dom."),
    SingleLineCase(name: "CR becomes a space", input: "To\rjest dom.", expected: "To jest dom."),
    SingleLineCase(name: "CRLF becomes a single space", input: "To\r\njest dom.", expected: "To jest dom."),
    SingleLineCase(name: "Unicode line separator becomes a space", input: "To\u{2028}jest dom.", expected: "To jest dom."),
    SingleLineCase(name: "Unicode paragraph separator becomes a space", input: "To\u{2029}jest dom.", expected: "To jest dom."),
]

@Test(arguments: singleLineCases)
func singleLineNormalizesLineBreaks(_ c: SingleLineCase) {
    #expect(singleLine(c.input) == c.expected)
}
