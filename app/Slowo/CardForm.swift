import SwiftUI

/// The sections of the seven fields of a translation card and the hint of the lists, for use inside a `Form`.
struct CardFieldsForm: View {
    @Binding var fields: CardFields

    var body: some View {
        Section("Po polsku") { TextField("Po polsku", text: $fields.pl) }
        Section("Po rosyjsku") { TextField("Po rosyjsku", text: $fields.ru) }
        Section("Znaczenie (po rosyjsku)") { TextField("Znaczenie (po rosyjsku)", text: $fields.meaningRu) }
        Section("Przykład po polsku") {
            TextField("Przykład po polsku", text: $fields.examplePl, axis: .vertical)
                .onChange(of: fields.examplePl) { _, newValue in
                    let normalized = singleLine(newValue)
                    if normalized != newValue {
                        fields.examplePl = normalized
                    }
                }
        }
        Section("Przykład po rosyjsku") {
            TextField("Przykład po rosyjsku", text: $fields.exampleRu, axis: .vertical)
                .onChange(of: fields.exampleRu) { _, newValue in
                    let normalized = singleLine(newValue)
                    if normalized != newValue {
                        fields.exampleRu = normalized
                    }
                }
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

/// The form of an AI draft: proposes adding a synonym to an existing matching card, or saves a new card.
struct CardCheckView: View {
    let cards: Cards
    let saved: (Components.Schemas.Card?) -> Void

    @State private var fields: CardFields
    @State private var proposals: [SynonymProposal] = []
    @State private var checkedProposals = false
    @State private var working = false
    @State private var error = ""
    @State private var failed = false

    init(fields: CardFields, cards: Cards, saved: @escaping (Components.Schemas.Card?) -> Void) {
        self.cards = cards
        self.saved = saved
        _fields = State(initialValue: fields)
    }

    private var proposalKey: String { "\(trimmed(fields.pl))\0\(trimmed(fields.ru))\0\(fields.alternativesPl)\0\(fields.alternativesRu)" }

    var body: some View {
        ThemedForm {
            if !proposals.isEmpty {
                Section {
                    ForEach(proposals) { proposal in
                        VStack(alignment: .leading, spacing: 6) {
                            Text("\(proposal.card.pl) / \(proposal.card.ru)")
                            Text(proposal.card.meaningRu)
                                .font(.footnote)
                                .foregroundStyle(.secondary)
                            switch proposal.outcome {
                            case let .add(pl, ru, update):
                                Button("Dodaj jako synonim (\((pl + ru).joined(separator: ", ")))") {
                                    Task { await merge(proposal.card.id, update) }
                                }
                                .disabled(working)
                            case .alreadyPresent:
                                Text(fields.kind == .idiom ? "Ten idiom jest już na tej fiszce." : "To słowo jest już na tej fiszce.")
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
                } header: {
                    Text("Już w kolekcji")
                } footer: {
                    Text(
                        fields.kind == .idiom
                            ? "Możesz dodać idiom jako synonim do istniejącej fiszki albo zapisać nową fiszkę przyciskiem „Zapisz”."
                            : "Możesz dodać słowo jako synonim do istniejącej fiszki albo zapisać nową fiszkę przyciskiem „Zapisz”."
                    )
                }
            }
            CardFieldsForm(fields: $fields)
        }
        .task(id: proposalKey) {
            if checkedProposals {
                try? await Task.sleep(for: .milliseconds(300))
                guard !Task.isCancelled else { return }
            }
            checkedProposals = true
            proposals = (try? await cards.synonymProposals(for: fields)) ?? []
        }
        .alert(error, isPresented: $failed) {}
        .navigationTitle(fields.kind == .idiom ? "Sprawdź idiom" : "Sprawdź fiszkę")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button("Zapisz") { Task { await save() } }
                    .disabled(working || !fields.isValid)
            }
        }
    }

    /// `saved` closes the form. A save also ends with no error when the user is not a member of the group any more.
    private func save() async {
        working = true
        defer { working = false }
        do {
            saved(try await cards.create(fields.create))
        } catch {
            self.error = errorMessage(error)
            failed = true
        }
    }

    private func merge(_ id: String, _ change: Components.Schemas.CardUpdate) async {
        working = true
        defer { working = false }
        do {
            saved(try await cards.update(id, change))
        } catch {
            self.error = errorMessage(error)
            failed = true
        }
    }
}
