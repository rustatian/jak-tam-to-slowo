import Foundation

/// The texts of a translation or idiom card in a form. Each list of other terms is one text with one term in each line.
struct CardFields: Hashable {
    var pl: String
    var ru: String
    var meaningRu: String
    var examplePl: String
    var exampleRu: String
    var alternativesPl: String
    var alternativesRu: String
    var kind: Components.Schemas.CardKind = .translation

    init(_ card: Components.Schemas.Card) {
        pl = card.pl
        ru = card.ru
        meaningRu = card.meaningRu
        examplePl = card.examplePl
        exampleRu = card.exampleRu
        alternativesPl = card.alternativesPl.joined(separator: "\n")
        alternativesRu = card.alternativesRu.joined(separator: "\n")
        kind = card.kind
    }

    /// A list that the draft does not have is an empty list.
    init(_ draft: Components.Schemas.CardCreate) {
        pl = draft.pl
        ru = draft.ru
        meaningRu = draft.meaningRu
        examplePl = draft.examplePl
        exampleRu = draft.exampleRu
        alternativesPl = (draft.alternativesPl ?? []).joined(separator: "\n")
        alternativesRu = (draft.alternativesRu ?? []).joined(separator: "\n")
        kind = draft.kind ?? .translation
    }

    /// The text rules of the server: `pl` has 1 to 200 code points (and at most 2 words for a translation card), `ru` and `meaningRu` have 1 to 200 code points,
    /// the examples have 1 to 500, and each list has at most 8 terms of 1 to 200.
    var isValid: Bool {
        let validPl = kind == .idiom ? fits(pl, 200) : fitsWord(pl, 200)
        return validPl && fits(ru, 200) && fits(meaningRu, 200) && fits(examplePl, 500) && fits(exampleRu, 500)
            && fitsTerms(alternativesPl) && fitsTerms(alternativesRu)
    }

    /// The trimmed texts and the term lists that differ from `original`, or nil when nothing differs.
    func changes(from original: CardFields) -> Components.Schemas.CardUpdate? {
        func text(_ field: KeyPath<CardFields, String>) -> String? {
            let new = trimmed(self[keyPath: field])
            return new == trimmed(original[keyPath: field]) ? nil : new
        }
        // A list with no terms goes as [], because an absent list keeps the old terms on the server.
        func list(_ field: KeyPath<CardFields, String>) -> [String]? {
            let new = terms(self[keyPath: field])
            return new == terms(original[keyPath: field]) ? nil : new
        }
        let update = Components.Schemas.CardUpdate(
            pl: text(\.pl), ru: text(\.ru), examplePl: text(\.examplePl), exampleRu: text(\.exampleRu), meaningRu: text(\.meaningRu),
            alternativesPl: list(\.alternativesPl), alternativesRu: list(\.alternativesRu)
        )
        return update == .init() ? nil : update
    }

    /// The body of a new card with the trimmed texts and the term lists.
    var create: Components.Schemas.CardCreate {
        .init(
            pl: trimmed(pl), ru: trimmed(ru), examplePl: trimmed(examplePl), exampleRu: trimmed(exampleRu), meaningRu: trimmed(meaningRu),
            alternativesPl: terms(alternativesPl), alternativesRu: terms(alternativesRu),
            kind: kind == .translation ? nil : kind
        )
    }

    /// Returns a proposal to merge this draft as a synonym into `existing` when the cards have the same kind and share a Polish or Russian term.
    func synonymProposal(for existing: Components.Schemas.Card) -> SynonymProposal? {
        guard existing.kind == kind else { return nil }
        let draftPl = trimmed(pl)
        let draftRu = trimmed(ru)
        let draftPlKey = searchKey(draftPl)
        let draftRuKey = searchKey(draftRu)
        let existingPlKeys = Set(([existing.pl] + existing.alternativesPl).map(searchKey))
        let existingRuKeys = Set(([existing.ru] + existing.alternativesRu).map(searchKey))
        let draftAltPlKeys = terms(alternativesPl).map(searchKey)
        let draftAltRuKeys = terms(alternativesRu).map(searchKey)
        let matches = (!draftPlKey.isEmpty && existingPlKeys.contains(draftPlKey))
            || (!draftRuKey.isEmpty && existingRuKeys.contains(draftRuKey))
            || draftAltPlKeys.contains(searchKey(existing.pl))
            || draftAltRuKeys.contains(searchKey(existing.ru))
        guard matches else { return nil }

        let addPl = (!draftPlKey.isEmpty && fits(draftPl, 200) && !existingPlKeys.contains(draftPlKey)) ? [draftPl] : []
        let addRu = (!draftRuKey.isEmpty && fits(draftRu, 200) && !existingRuKeys.contains(draftRuKey)) ? [draftRu] : []
        if addPl.isEmpty && addRu.isEmpty {
            return SynonymProposal(card: existing, outcome: .alreadyPresent)
        }
        if existing.alternativesPl.count + addPl.count > 8 || existing.alternativesRu.count + addRu.count > 8 {
            return SynonymProposal(card: existing, outcome: .full)
        }
        let update = Components.Schemas.CardUpdate(
            alternativesPl: addPl.isEmpty ? nil : existing.alternativesPl + addPl,
            alternativesRu: addRu.isEmpty ? nil : existing.alternativesRu + addRu
        )
        return SynonymProposal(card: existing, outcome: .add(pl: addPl, ru: addRu, update: update))
    }
}

/// Proposal to add a drafted card's term(s) as synonyms to an existing translation card instead of creating a duplicate.
struct SynonymProposal: Sendable, Equatable, Identifiable {
    enum Outcome: Sendable, Equatable {
        case add(pl: [String], ru: [String], update: Components.Schemas.CardUpdate)
        case alreadyPresent
        case full
    }

    let card: Components.Schemas.Card
    let outcome: Outcome

    var id: String { card.id }
}

func trimmed(_ text: String) -> String {
    text.trimmingCharacters(in: .whitespacesAndNewlines)
}

/// Replaces line breaks (including CRLF, line separator, and paragraph separator) with single spaces.
func singleLine(_ text: String) -> String {
    guard text.contains(where: \.isNewline) else { return text }
    return String(text.map { $0.isNewline ? " " : $0 })
}

/// Normalized lookup key matching the backend searchKey: NFC, lowercase, ё -> е, collapsed whitespace, no Polish marks.
func searchKey(_ text: String) -> String {
    let polish: [Character: Character] = [
        "ą": "a", "ć": "c", "ę": "e", "ł": "l", "ń": "n", "ó": "o", "ś": "s", "ź": "z", "ż": "z", "ё": "е",
    ]
    let collapsed = text.precomposedStringWithCanonicalMapping
        .lowercased()
        .split(whereSeparator: \.isWhitespace)
        .joined(separator: " ")
    return String(collapsed.map { polish[$0] ?? $0 })
}

/// The trimmed lines that are not empty. `Character.isNewline` also matches a pasted CR LF.
private func terms(_ text: String) -> [String] {
    text.split(whereSeparator: \.isNewline).map { trimmed(String($0)) }.filter { !$0.isEmpty }
}

/// Control characters, line/paragraph separators, and bidi controls are rejected by the server.
func isDisallowedScalar(_ scalar: Unicode.Scalar) -> Bool {
    let properties = scalar.properties
    return properties.generalCategory == .control
        || properties.generalCategory == .lineSeparator
        || properties.generalCategory == .paragraphSeparator
        || properties.isBidiControl
}

/// The server counts code points, and one grapheme cluster can have more than one code point.
func fits(_ text: String, _ max: Int) -> Bool {
    let scalars = trimmed(text).unicodeScalars
    return (1...max).contains(scalars.count) && !scalars.contains(where: isDisallowedScalar)
}

/// Single word, Polish reflexive verb (`<verb> się`), or two-word compound term (1 to `max` code points, at most 2 words).
func fitsWord(_ text: String, _ max: Int) -> Bool {
    fits(text, max) && trimmed(text).split(whereSeparator: \.isWhitespace).count <= 2
}

private func fitsTerms(_ text: String) -> Bool {
    let list = terms(text)
    return list.count <= 8 && list.allSatisfy { fits($0, 200) }
}
