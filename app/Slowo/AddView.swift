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
    @State private var savedCards: [Components.Schemas.Card] = []
    @State private var checkingDraft = false
    @State private var similar: Similar?
    @State private var grammarText = ""
    @State private var grammarSaved = false
    @State private var checking = false
    @State private var draftToken = 0
    @State private var checkToken = 0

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

    private var waiting: Bool { draft.waiting }

    private var isIdiom: Bool { mode == .idiom }
    private var draftKind: Components.Schemas.DraftKind { isIdiom ? .idiom : .translation }
    private var cardKind: Components.Schemas.CardKind { isIdiom ? .idiom : .translation }

    /// The condition of the button and of the Return key. The field shows also without the AI consent.
    private var canRequest: Bool {
        profile.me?.aiConsentAt != nil
            && (isIdiom ? fits(text, 200) : fitsWord(text, 200))
            && !waiting
            && !draft.saving
            && draft.cards.isEmpty
    }

    /// The grammar text as `GrammarCheck` sends it: line breaks become spaces.
    private var normalizedGrammarText: String {
        trimmed(grammarText.split(whereSeparator: \.isNewline).joined(separator: " "))
    }

    /// A new check cannot replace the cards of a check that are not saved or removed.
    private var canCheck: Bool { fits(normalizedGrammarText, 500) && !check.waiting && check.cards.isEmpty }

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
        .navigationDestination(isPresented: $checkingDraft) {
            CardCheckView(draft: draft, cards: cards) { created in
                text = ""
                savedCards = created
            }
        }
        .onChange(of: draft.cards.isEmpty) { _, isEmpty in
            if isEmpty {
                checkingDraft = false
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
        // The save clears the field, so an empty text keeps the saved confirmation and the link to a single saved card.
        .onChange(of: text) { _, new in
            draftToken &+= 1
            draft.reset()
            error = nil
            if !new.isEmpty { savedCards = [] }
        }
        .onChange(of: grammarText) { _, new in
            checkToken &+= 1
            check.reset()
            error = nil
            if !new.isEmpty { grammarSaved = false }
        }
        .onChange(of: mode) {
            draftToken &+= 1
            draft.reset()
            error = nil
            savedCards = []
        }
        .onChange(of: profile.me?.groupId) {
            draftToken &+= 1
            checkToken &+= 1
            draft.reset()
            check.reset()
            error = nil
            savedCards = []
        }
        .sensoryFeedback(.success, trigger: savedCards.count) { _, new in new > 0 }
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
                .disabled(waiting || draft.saving || check.waiting)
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
                .disabled(waiting || draft.saving)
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
        if waiting || !draft.cards.isEmpty || !savedCards.isEmpty || error != nil {
            Section {
                if waiting {
                    ProgressView("Proszę czekać…")
                }
                if !draft.cards.isEmpty {
                    Button { checkingDraft = true } label: {
                        Label("Sprawdź znaczenia (\(draft.cards.count))", systemImage: "rectangle.stack.badge.checkmark")
                    }
                    .buttonStyle(SecondaryButtonStyle(tint: isIdiom ? Theme.idiom : Theme.accent))
                    .disabled(draft.saving)
                    .padding(.vertical, 4)
                }
                if savedCards.count == 1, let saved = savedCards.first {
                    NavigationLink(value: saved) {
                        Label("Otwórz zapisaną fiszkę", systemImage: "checkmark.circle.fill")
                            .foregroundStyle(Theme.good)
                    }
                }
            } footer: {
                if let error {
                    Text(error).foregroundStyle(.red)
                } else if !savedCards.isEmpty {
                    Text(savedConfirmationText(savedCards.count))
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
                    .disabled(waiting || draft.saving)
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

    private func savedConfirmationText(_ count: Int) -> String {
        if count == 1 {
            return "Fiszka zapisana w kolekcji grupy."
        }
        let mod10 = count % 10
        let mod100 = count % 100
        let noun = ((2...4).contains(mod10) && !(12...14).contains(mod100)) ? "fiszki" : "fiszek"
        return "Zapisano \(count) \(noun) w kolekcji grupy."
    }

    private func request() {
        error = nil
        draftToken &+= 1
        let token = draftToken
        Task {
            do {
                try await draft.request(text: text, kind: draftKind)
                guard draftToken == token else { return }
                checkingDraft = !draft.cards.isEmpty
            } catch {
                guard draftToken == token else { return }
                self.error = errorMessage(error)
            }
        }
    }

    /// The request continues when the learner changes the tab, so the check screen is open when the learner comes back.
    private func requestCheck() {
        error = nil
        checkToken &+= 1
        let token = checkToken
        Task {
            do {
                try await check.request(text: grammarText)
                guard checkToken == token else { return }
                checking = !check.cards.isEmpty
            } catch {
                guard checkToken == token else { return }
                self.error = errorMessage(error)
            }
        }
    }
}
