import SwiftUI

/// Three modes, or the text for a user with no group. `Słówko` and `Idiom` draft a word or multi-word idiom with AI, show meanings and similar cards.
/// The mode `Gramatyka` has the field of a text, its grammar check and the row that opens the cards of the check.
struct AddView: View {
    let profile: Profile
    let cards: Cards
    let draft: CardDraft
    let check: GrammarCheck
    let offerConsent: () -> Void

    @State private var mode = Mode.word
    @State private var text = ""
    @State private var error: String?
    @State private var saved: Components.Schemas.Card?
    @State private var similar: Similar?
    @State private var grammarText = ""
    @State private var grammarSaved = false
    @State private var checking = false

    private enum Mode: Equatable, CaseIterable {
        case word, idiom, grammar

        var title: LocalizedStringKey {
            switch self {
            case .word: "Słówko"
            case .idiom: "Idiom"
            case .grammar: "Gramatyka"
            }
        }

        var systemImage: String {
            switch self {
            case .word: "book.closed.fill"
            case .idiom: "quote.bubble.fill"
            case .grammar: "text.badge.checkmark"
            }
        }

        var tint: Color {
            switch self {
            case .word: Theme.accent
            case .idiom: Theme.idiom
            case .grammar: Theme.grammar
            }
        }
    }

    /// The last answer of the search of similar cards.
    private enum Similar {
        case cards([Components.Schemas.Card])
        case failed
    }

    private struct SearchKey: Equatable {
        let groupId: String?
        let query: String
        let mode: Mode
    }

    /// The text of the field as the model sends it, so that a space at an end does not start a search.
    private var query: String { text.trimmingCharacters(in: .whitespacesAndNewlines) }

    private var waiting: Bool { draft.step == .waiting }

    private var isIdiom: Bool { mode == .idiom }
    private var draftKind: Components.Schemas.DraftKind { isIdiom ? .idiom : .translation }
    private var cardKind: Components.Schemas.CardKind { isIdiom ? .idiom : .translation }

    /// The condition of the button and of the Return key. The field shows also without the AI consent.
    private var canRequest: Bool {
        profile.me?.aiConsentAt != nil && (isIdiom ? fits(text, 200) : fitsWord(text, 200)) && !waiting
    }

    /// The grammar text as `GrammarCheck` sends it: line breaks become spaces.
    private var normalizedGrammarText: String {
        trimmed(grammarText.split(whereSeparator: \.isNewline).joined(separator: " "))
    }

    /// A new check cannot replace the cards of a check that are not saved or removed.
    private var canCheck: Bool { fits(normalizedGrammarText, 500) && !check.waiting && check.cards.isEmpty }

    /// The fields of a draft card. Back from the check screen sets nil, which drops the draft.
    private var checked: Binding<CardFields?> {
        Binding {
            if case let .card(fields) = draft.step { fields } else { nil }
        } set: {
            if $0 == nil { draft.reset() }
        }
    }

    var body: some View {
        ZStack {
            if profile.me?.groupId == nil {
                NoGroupView()
            } else {
                form
            }
        }
        .groundBackground(mood: .add)
        .navigationTitle("Dodaj")
        // The destination sits outside the Form and outside the branch for no group, so a change of the branch does not close the check screen.
        .navigationDestination(item: checked) {
            CardCheckView(fields: $0, cards: cards) { card in
                text = ""
                saved = card
                draft.reset()
            }
        }
        .navigationDestination(for: Components.Schemas.Card.self) { CardEditView(card: $0, cards: cards) }
        // The check screen shows only while the model has a card, so it closes after the save or the removal of the last card.
        .navigationDestination(isPresented: $checking) {
            GrammarCheckView(check: check) {
                grammarText = ""
                grammarSaved = true
            }
        }
        .onChange(of: check.cards.isEmpty) { _, isEmpty in
            if isEmpty {
                checking = false
            }
        }
        .task(id: SearchKey(groupId: profile.me?.groupId, query: query, mode: mode)) {
            guard mode != .grammar, !query.isEmpty else {
                similar = nil
                return
            }
            // A new text cancels this task, so a search starts 300 ms after the last key, and the answer of a cancelled search changes nothing.
            try? await Task.sleep(for: .milliseconds(300))
            guard !Task.isCancelled else { return }
            do {
                let found = try await cards.similar(to: query, kind: cardKind)
                guard !Task.isCancelled else { return }
                similar = .cards(found)
            } catch {
                guard !Task.isCancelled else { return }
                similar = .failed
            }
        }
        // The save clears the field, so an empty text keeps the line "Fiszka zapisana." and the link to the card.
        .onChange(of: text) { _, new in
            draft.reset()
            error = nil
            if !new.isEmpty { saved = nil }
        }
        .onChange(of: grammarText) { _, new in
            check.reset()
            error = nil
            if !new.isEmpty { grammarSaved = false }
        }
        .onChange(of: mode) {
            draft.reset()
            error = nil
            saved = nil
        }
        .sensoryFeedback(.success, trigger: saved?.id) { _, new in new != nil }
        .sensoryFeedback(.success, trigger: grammarSaved) { _, new in new }
    }

    private var form: some View {
        ThemedForm(mood: nil) {
            Section {
                HStack(spacing: 8) {
                    ForEach(Mode.allCases, id: \.self) { option in
                        Button {
                            mode = option
                        } label: {
                            VStack(spacing: 3) {
                                Image(systemName: option.systemImage)
                                    .font(.caption.bold())
                                Text(option.title)
                                    .font(.caption.bold())
                                    .lineLimit(1)
                                    .minimumScaleFactor(0.85)
                            }
                        }
                        .buttonStyle(
                            TactilePillButtonStyle(
                                isSelected: mode == option,
                                tint: option.tint,
                                cornerRadius: 14,
                                fullWidth: true
                            )
                        )
                    }
                }
                .disabled(waiting || check.waiting)
                .padding(.vertical, 2)
                .listRowInsets(EdgeInsets())
                .listRowBackground(Color.clear)
            }
            Section {
                modeHeroBanner
                    .listRowInsets(EdgeInsets())
                    .listRowBackground(Color.clear)
            }
            switch mode {
            case .word, .idiom:
                wordSections
            case .grammar:
                grammarSections
            }
        }
    }

    @ViewBuilder private var modeHeroBanner: some View {
        switch mode {
        case .word:
            HeroBannerCard(
                systemImage: "book.closed.fill",
                title: "Nowe słówko z AI",
                subtitle: "Wpisz słowo — przygotujemy tłumaczenie, znaczenie i przykłady.",
                gradient: Theme.heroGradient,
                edgeColor: Theme.accent
            )
        case .idiom:
            HeroBannerCard(
                systemImage: "quote.bubble.fill",
                title: "Nowy idiom",
                subtitle: "Dodaj polskie lub rosyjskie wyrażenie wielowyrazowe.",
                gradient: Theme.idiomGradient,
                edgeColor: Theme.idiom
            )
        case .grammar:
            HeroBannerCard(
                systemImage: "text.badge.checkmark",
                title: "Sprawdź gramatykę",
                subtitle: "Wklej zdanie po polsku, a stworzymy fiszki z błędów.",
                gradient: Theme.grammarGradient,
                edgeColor: Theme.grammar
            )
        }
    }

    @ViewBuilder private var wordSections: some View {
        Section {
            TextField(isIdiom ? "Idiom lub wyrażenie" : "Słowo", text: $text)
                // The keyboard applies a pending correction when a card form opens, and that changes the text and its similar cards.
                .autocorrectionDisabled()
                .disabled(waiting)
                .onSubmit { if canRequest { request() } }
        } header: {
            Text(isIdiom ? "Idiom" : "Słowo")
        } footer: {
            if isIdiom {
                Text("Wpisz idiom lub wyrażenie wielowyrazowe po polsku albo po rosyjsku.")
            } else {
                Text("Wpisz słowo po polsku albo po rosyjsku. Dozwolone są też czasowniki z „się” i krótkie terminy dwuwyrazowe.")
            }
        }
        Section {
            if profile.me?.aiConsentAt == nil {
                Text("Do przygotowania fiszki potrzebna jest zgoda na AI.")
                Button(action: offerConsent) {
                    Label("Udziel zgody", systemImage: "hand.thumbsup.fill")
                }
                .buttonStyle(SecondaryButtonStyle(tint: Theme.accent))
                .padding(.vertical, 4)
            } else {
                Button { request() } label: {
                    Label("Przygotuj fiszkę", systemImage: "sparkles")
                }
                .disabled(!canRequest)
                .primaryButtonRow(tint: isIdiom ? Theme.idiom : Theme.accent)
            }
        }
        // The primary button is the only row of its section, so the other rows have their own section.
        if waiting || saved != nil || error != nil {
            Section {
                if waiting {
                    ProgressView("Proszę czekać…")
                }
                if let saved {
                    NavigationLink(value: saved) {
                        Label("Otwórz zapisaną fiszkę", systemImage: "checkmark.circle.fill")
                            .foregroundStyle(Theme.good)
                    }
                }
            } footer: {
                if let error {
                    Text(error).foregroundStyle(.red)
                } else if saved != nil {
                    Text("Fiszka zapisana w kolekcji grupy.")
                }
            }
        }
        if profile.me?.aiConsentAt != nil, case let .choices(meanings) = draft.step {
            Section("Wybierz znaczenie") {
                ForEach(meanings, id: \.self) { meaning in
                    Button(meaning) { request(meaning: meaning) }
                }
            }
        }
        similarSection
    }

    @ViewBuilder private var grammarSections: some View {
        Section {
            TextField("Twoje zdanie", text: $grammarText, axis: .vertical)
                // The mistakes of the learner are the input of the check, so the keyboard must not correct them.
                .autocorrectionDisabled()
                .disabled(check.waiting)
        } header: {
            Text("Twoje zdanie")
        } footer: {
            HStack(alignment: .firstTextBaseline) {
                Text("Wpisz słowo, wyrażenie albo zdanie po polsku.")
                Spacer()
                Text("\(normalizedGrammarText.unicodeScalars.count)/500").monospacedDigit()
            }
        }
        Section {
            if profile.me?.aiConsentAt == nil {
                Text("Do sprawdzenia gramatyki potrzebna jest zgoda na AI.")
                Button(action: offerConsent) {
                    Label("Udziel zgody", systemImage: "hand.thumbsup.fill")
                }
                .buttonStyle(SecondaryButtonStyle(tint: Theme.grammar))
                .padding(.vertical, 4)
            } else {
                Button { requestCheck() } label: {
                    Label("Sprawdź gramatykę", systemImage: "wand.and.stars")
                }
                .disabled(!canCheck)
                .primaryButtonRow(tint: Theme.grammar)
            }
        }
        if check.waiting || !check.cards.isEmpty || error != nil || check.clean || grammarSaved {
            Section {
                if check.waiting {
                    ProgressView("Sprawdzanie gramatyki…")
                    Text("To może potrwać kilka minut.").foregroundStyle(.secondary)
                }
                if !check.cards.isEmpty {
                    Button { checking = true } label: {
                        Label("Sprawdź fiszki", systemImage: "rectangle.stack.badge.checkmark")
                    }
                    .buttonStyle(SecondaryButtonStyle(tint: Theme.grammar))
                    .padding(.vertical, 4)
                }
            } footer: {
                if let error {
                    Text(error).foregroundStyle(.red)
                } else if check.clean {
                    Text("Nie znaleziono błędów gramatycznych.")
                } else if grammarSaved {
                    Text("Zapisano.")
                }
            }
        }
    }

    @ViewBuilder private var similarSection: some View {
        switch similar {
        case let .cards(found) where !found.isEmpty:
            Section("Już w kolekcji") {
                ForEach(found, id: \.id) { card in
                    NavigationLink(value: card) {
                        Text(verbatim: "\(card.pl) / \(card.ru)")
                    }
                    // The draft cannot end under an open card form.
                    .disabled(waiting)
                }
            }
        case .cards:
            Section {
                Text(isIdiom ? "Brak podobnych idiomów." : "Brak podobnych słówek.").foregroundStyle(.secondary)
            }
        case .failed:
            Section {
                Text(
                    isIdiom
                        ? "Nie udało się wyszukać podobnych idiomów. Sprawdź kolekcję „Idiomy” na karcie „Słówka”."
                        : "Nie udało się wyszukać podobnych słówek. Sprawdź kolekcję „Słówka” na karcie „Słówka”."
                ).foregroundStyle(.secondary)
            }
        case nil:
            EmptyView()
        }
    }

    private func request(meaning: String? = nil) {
        error = nil
        Task {
            do {
                try await draft.request(text: text, kind: draftKind, meaning: meaning)
            } catch {
                self.error = errorMessage(error)
            }
        }
    }

    /// The request continues when the learner changes the tab, so the check screen is open when the learner comes back.
    private func requestCheck() {
        error = nil
        Task {
            do {
                try await check.request(text: grammarText)
                checking = !check.cards.isEmpty
            } catch {
                self.error = errorMessage(error)
            }
        }
    }
}
