import SwiftUI

/// Single-line text field that normalizes pasted line breaks into spaces.
private struct SingleLineExampleField: View {
    let title: LocalizedStringKey
    @Binding var text: String

    var body: some View {
        TextField(title, text: $text, axis: .vertical)
            .onChange(of: text) { _, newValue in
                let normalized = singleLine(newValue)
                if normalized != newValue {
                    text = normalized
                }
            }
    }
}

/// The sections of the seven fields of a translation card and the hint of the lists, for use inside a `Form`.
struct CardFieldsForm: View {
    @Binding var fields: CardFields

    var body: some View {
        Section("Po polsku") { TextField("Po polsku", text: $fields.pl) }
        Section("Po rosyjsku") { TextField("Po rosyjsku", text: $fields.ru) }
        Section("Znaczenie (po rosyjsku)") { TextField("Znaczenie (po rosyjsku)", text: $fields.meaningRu) }
        Section("Przykład po polsku") {
            SingleLineExampleField(title: "Przykład po polsku", text: $fields.examplePl)
        }
        Section("Przykład po rosyjsku") {
            SingleLineExampleField(title: "Przykład po rosyjsku", text: $fields.exampleRu)
        }
        Section("Inne odpowiedzi po polsku") { TextField("Inne odpowiedzi po polsku", text: $fields.alternativesPl, axis: .vertical) }
        Section {
            TextField("Inne odpowiedzi po rosyjsku", text: $fields.alternativesRu, axis: .vertical)
        } header: {
            Text("Inne odpowiedzi po rosyjsku")
        } footer: {
            Text("Inne poprawne odpowiedzi: do ośmiu dla każdego języka, jedna w wierszu. Do 200 znaków na odpowiedź.")
        }
    }
}

/// The form of a saved translation card: a save of the changed fields, and the archive.
struct CardEditView: View {
    let card: Components.Schemas.Card
    let cards: Cards

    @State private var fields: CardFields
    @State private var working = false
    @State private var error = ""
    @State private var failed = false
    @State private var confirmArchive = false
    @Environment(\.dismiss) private var dismiss

    init(card: Components.Schemas.Card, cards: Cards) {
        self.card = card
        self.cards = cards
        _fields = State(initialValue: CardFields(card))
    }

    private var change: Components.Schemas.CardUpdate? { fields.changes(from: CardFields(card)) }

    var body: some View {
        ThemedForm {
            CardFieldsForm(fields: $fields)
                .disabled(working)
            Section {
                Button("Do archiwum", role: .destructive) { confirmArchive = true }
                    .disabled(working)
                    .confirmationDialog("Przenieść fiszkę do archiwum?", isPresented: $confirmArchive, titleVisibility: .visible) {
                        Button("Do archiwum", role: .destructive) {
                            Task { await run { try await cards.archive(card.id) } }
                        }
                    } message: {
                        Text("Fiszka zniknie u wszystkich osób w grupie. Tej czynności nie można cofnąć.")
                    }
            }
        }
        .alert(error, isPresented: $failed) {}
        .navigationTitle(card.kind == .idiom ? "Idiom" : "Fiszka")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button("Zapisz") { Task { await save() } }
                    .disabled(working || !fields.isValid || change == nil)
            }
        }
    }

    private func save() async {
        guard let change else { return }
        await run { try await cards.update(card.id, change) }
    }

    /// Closes the form after a call with no error. A call also ends with no error when the user is not a member of the group any more.
    private func run(_ call: () async throws -> Void) async {
        working = true
        defer { working = false }
        do {
            try await call()
            dismiss()
        } catch {
            self.error = errorMessage(error)
            failed = true
        }
    }
}

/// Deduplicates concurrent synonym lookup requests across sibling draft sections for shared homonym terms.
@MainActor
private final class SynonymCandidateCache {
    private struct QueryKey: Hashable {
        let kind: Components.Schemas.CardKind
        let term: String
    }

    private var resolved: [QueryKey: [Components.Schemas.Card]] = [:]
    private var inFlight: [QueryKey: Task<[Components.Schemas.Card], Error>] = [:]

    func candidates(pl: String, ru: String, kind: Components.Schemas.CardKind, cards: Cards) async throws -> [Components.Schemas.Card] {
        let queries = [trimmed(pl), trimmed(ru)].reduce(into: [String]()) { list, q in
            guard !q.isEmpty, !list.contains(where: { searchKey($0) == searchKey(q) }) else { return }
            list.append(q)
        }
        guard !queries.isEmpty else { return [] }
        let results = try await withThrowingTaskGroup(of: (Int, [Components.Schemas.Card]).self) { group in
            for (index, q) in queries.enumerated() {
                group.addTask {
                    (index, try await self.lookup(q, kind: kind, cards: cards))
                }
            }
            var ordered = Array<[Components.Schemas.Card]?>(repeating: nil, count: queries.count)
            for try await (index, batch) in group {
                ordered[index] = batch
            }
            return ordered.compactMap { $0 }
        }
        var seen = Set<String>()
        var merged: [Components.Schemas.Card] = []
        for batch in results {
            for card in batch where seen.insert(card.id).inserted {
                merged.append(card)
            }
        }
        return merged
    }

    private func lookup(_ query: String, kind: Components.Schemas.CardKind, cards: Cards) async throws -> [Components.Schemas.Card] {
        let key = QueryKey(kind: kind, term: searchKey(query))
        if let cached = resolved[key] {
            return cached
        }
        if let task = inFlight[key] {
            return try await task.value
        }
        let task = Task { @MainActor in
            try await cards.synonymMatches(for: query, kind: kind)
        }
        inFlight[key] = task
        do {
            let found = try await task.value
            inFlight[key] = nil
            resolved[key] = found
            return found
        } catch {
            inFlight[key] = nil
            throw error
        }
    }
}

/// One drafted meaning section with stable structural identity, live synonym proposals, and editable fields.
private struct DraftCardSection: View {
    @Binding var item: DraftItem
    let cards: Cards
    let candidateCache: SynonymCandidateCache
    let updatedCards: [String: Components.Schemas.Card]
    let working: Bool
    let canRemove: Bool
    let onMerge: (String, Components.Schemas.CardUpdate) -> Void
    let onRemove: () -> Void

    @State private var candidates: [Components.Schemas.Card] = []
    @State private var checkedCandidates = false

    private struct CandidateKey: Equatable {
        let pl: String
        let ru: String
        let kind: Components.Schemas.CardKind
    }

    private var candidateKey: CandidateKey {
        CandidateKey(pl: trimmed(item.fields.pl), ru: trimmed(item.fields.ru), kind: item.fields.kind)
    }

    private var proposals: [SynonymProposal] {
        let effective = candidates.map { updatedCards[$0.id] ?? $0 }
        return Array(effective.compactMap { item.fields.synonymProposal(for: $0) }.prefix(5))
    }

    private var headerText: String {
        let pl = trimmed(item.fields.pl)
        let meaning = trimmed(item.fields.meaningRu)
        if !pl.isEmpty && !meaning.isEmpty {
            return "\(pl) · \(meaning)"
        }
        return pl.isEmpty ? "Znaczenie" : pl
    }

    var body: some View {
        Section {
            if !proposals.isEmpty {
                Text("Podobne w kolekcji")
                    .font(.caption.bold())
                    .foregroundStyle(.secondary)
                ForEach(proposals) { proposal in
                    VStack(alignment: .leading, spacing: 6) {
                        Text("\(proposal.card.pl) / \(proposal.card.ru)")
                            .font(.subheadline.bold())
                        Text(proposal.card.meaningRu)
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                        switch proposal.outcome {
                        case let .add(pl, ru, update):
                            Button("Dodaj jako synonim (\((pl + ru).joined(separator: ", ")))") {
                                onMerge(proposal.card.id, update)
                            }
                            .disabled(working)
                        case .alreadyPresent:
                            Text(item.fields.kind == .idiom ? "Ten idiom jest już na tej fiszce." : "To słowo jest już na tej fiszce.")
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                        case .full:
                            Text("Ta fiszka ma już 8 innych odpowiedzi.")
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                        }
                    }
                    .padding(.vertical, 2)
                }
            }
            VStack(alignment: .leading, spacing: 4) {
                Text("Po polsku").font(.caption).foregroundStyle(.secondary)
                TextField("Po polsku", text: $item.fields.pl)
                    .disabled(working)
            }
            VStack(alignment: .leading, spacing: 4) {
                Text("Po rosyjsku").font(.caption).foregroundStyle(.secondary)
                TextField("Po rosyjsku", text: $item.fields.ru)
                    .disabled(working)
            }
            VStack(alignment: .leading, spacing: 4) {
                Text("Znaczenie (po rosyjsku)").font(.caption).foregroundStyle(.secondary)
                TextField("Znaczenie (po rosyjsku)", text: $item.fields.meaningRu)
                    .disabled(working)
            }
            VStack(alignment: .leading, spacing: 4) {
                Text("Przykład po polsku").font(.caption).foregroundStyle(.secondary)
                SingleLineExampleField(title: "Przykład po polsku", text: $item.fields.examplePl)
                    .disabled(working)
            }
            VStack(alignment: .leading, spacing: 4) {
                Text("Przykład po rosyjsku").font(.caption).foregroundStyle(.secondary)
                SingleLineExampleField(title: "Przykład po rosyjsku", text: $item.fields.exampleRu)
                    .disabled(working)
            }
            DisclosureGroup("Inne odpowiedzi") {
                VStack(alignment: .leading, spacing: 4) {
                    Text("Inne odpowiedzi po polsku").font(.caption).foregroundStyle(.secondary)
                    TextField("Inne odpowiedzi po polsku", text: $item.fields.alternativesPl, axis: .vertical)
                        .disabled(working)
                }
                VStack(alignment: .leading, spacing: 4) {
                    Text("Inne odpowiedzi po rosyjsku").font(.caption).foregroundStyle(.secondary)
                    TextField("Inne odpowiedzi po rosyjsku", text: $item.fields.alternativesRu, axis: .vertical)
                        .disabled(working)
                }
                Text("Do ośmiu dla każdego języka, jedna w wierszu.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
            if canRemove {
                Button("Usuń znaczenie", role: .destructive, action: onRemove)
                    .disabled(working)
            }
        } header: {
            Text(verbatim: headerText)
        }
        .task(id: candidateKey) {
            if checkedCandidates {
                try? await Task.sleep(for: .milliseconds(300))
                guard !Task.isCancelled else { return }
            }
            checkedCandidates = true
            let found = (try? await candidateCache.candidates(pl: candidateKey.pl, ru: candidateKey.ru, kind: candidateKey.kind, cards: cards)) ?? []
            guard !Task.isCancelled else { return }
            candidates = found
        }
    }
}

/// Review screen for one or multiple AI-drafted meanings: edit fields, merge duplicates as synonyms, remove meanings, or save in batch.
struct CardCheckView: View {
    @Bindable var draft: CardDraft
    let cards: Cards
    let saved: ([Components.Schemas.Card]) -> Void

    @State private var candidateCache = SynonymCandidateCache()
    @State private var updatedCards: [String: Components.Schemas.Card] = [:]
    @State private var error = ""
    @State private var failed = false

    private var isSingle: Bool { draft.cards.count == 1 }

    private var navigationTitleText: LocalizedStringKey {
        guard let first = draft.cards.first else { return "Sprawdź fiszkę" }
        if isSingle {
            return first.fields.kind == .idiom ? "Sprawdź idiom" : "Sprawdź fiszkę"
        }
        return "Sprawdź znaczenia"
    }

    var body: some View {
        ThemedForm {
            ForEach($draft.cards) { $item in
                DraftCardSection(
                    item: $item,
                    cards: cards,
                    candidateCache: candidateCache,
                    updatedCards: updatedCards,
                    working: draft.saving,
                    canRemove: draft.cards.count > 1,
                    onMerge: { cardId, update in
                        Task { await merge(item.id, into: cardId, update) }
                    },
                    onRemove: { draft.remove(item.id) }
                )
            }
        }
        .alert(error, isPresented: $failed) {}
        .navigationTitle(navigationTitleText)
        .navigationBarTitleDisplayMode(.inline)
        .navigationBarBackButtonHidden(draft.saving)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button(isSingle ? "Zapisz" : "Zapisz (\(draft.cards.count))") { Task { await save() } }
                    .disabled(draft.saving || draft.cards.isEmpty || !draft.cards.allSatisfy(\.fields.isValid))
            }
        }
    }

    private func save() async {
        do {
            if case let .saved(created) = try await draft.saveAll() {
                saved(created)
            }
        } catch {
            self.error = errorMessage(error)
            failed = true
        }
    }

    private func merge(_ draftId: Int, into cardId: String, _ change: Components.Schemas.CardUpdate) async {
        do {
            switch try await draft.merge(draftId, into: cardId, change: change) {
            case let .merged(merged):
                updatedCards[merged.id] = merged
                if draft.cards.isEmpty {
                    saved([merged])
                }
            case .lostMembership:
                saved([])
            case .superseded:
                return
            }
        } catch {
            self.error = errorMessage(error)
            failed = true
        }
    }
}
