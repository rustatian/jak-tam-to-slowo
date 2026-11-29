import SwiftUI

/// The cards of the group with a search field and a Słówka / Idiomy switch, or the text for a user with no group.
struct WordsView: View {
    let profile: Profile
    let cards: Cards

    @State private var collection = CollectionTab.words
    @State private var search = ""
    @State private var failed = false
    @State private var moreFailed = false
    @State private var error: String?

    private enum CollectionTab: Equatable {
        case words, idioms

        var kinds: [Components.Schemas.CardKind] {
            switch self {
            case .words: [.translation, .grammar]
            case .idioms: [.idiom]
            }
        }

        var title: LocalizedStringKey {
            switch self {
            case .words: "Słówka"
            case .idioms: "Idiomy"
            }
        }

        var searchPrompt: LocalizedStringKey {
            switch self {
            case .words: "Szukaj słówek"
            case .idioms: "Szukaj idiomów"
            }
        }

        var emptyTitle: LocalizedStringKey {
            switch self {
            case .words: "Nie ma jeszcze słówek."
            case .idioms: "Nie ma jeszcze idiomów."
            }
        }

        var emptyDescription: LocalizedStringKey {
            switch self {
            case .words: "Dodaj pierwsze słówko na karcie „Dodaj”."
            case .idioms: "Dodaj pierwszy idiom na karcie „Dodaj”."
            }
        }

        var emptyIcon: String {
            switch self {
            case .words: "books.vertical"
            case .idioms: "quote.bubble"
            }
        }
    }

    private struct LoadKey: Equatable {
        let groupId: String?
        let query: String
        let collection: CollectionTab
    }

    /// The search text as the model sends it, so that a space at an end does not start a load.
    private var query: String { search.trimmingCharacters(in: .whitespacesAndNewlines) }

    var body: some View {
        // The ZStack keeps one identity for all states, so a change of the state does not start the task again.
        ZStack {
            if profile.me?.groupId == nil {
                NoGroupView()
            } else {
                // The search field sits on one container of the list states, so a change of the state does not end the search.
                ZStack { content }
                    .searchable(text: $search, prompt: collection.searchPrompt)
            }
        }
        .groundBackground()
        .navigationTitle(collection.title)
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if profile.me?.groupId != nil {
                ToolbarItem(placement: .principal) {
                    Picker("Kolekcja", selection: $collection) {
                        Text("Słówka").tag(CollectionTab.words)
                        Text("Idiomy").tag(CollectionTab.idioms)
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .frame(maxWidth: 220)
                }
            }
        }
        // The destination sits outside the List, so the form stays open when a load removes the row of its card.
        .navigationDestination(for: Components.Schemas.Card.self) { card in
            if let grammar = card.grammar {
                GrammarCardView(card: card, grammar: grammar, cards: cards)
            } else {
                CardEditView(card: card, cards: cards)
            }
        }
        .task(id: LoadKey(groupId: profile.me?.groupId, query: query, collection: collection)) {
            // A new text cancels this task, so a load starts 300 ms after the last change of the text.
            if !query.isEmpty {
                try? await Task.sleep(for: .milliseconds(300))
                guard !Task.isCancelled else { return }
            }
            await load()
        }
    }

    @ViewBuilder private var content: some View {
        if let list = cards.cards {
            ThemedList {
                Section {
                    ForEach(list, id: \.id) { card in
                        NavigationLink(value: card) {
                            HStack(spacing: 12) {
                                RoundedRectangle(cornerRadius: 10)
                                    .fill(card.kind.badgeColor.opacity(0.14))
                                    .frame(width: 34, height: 34)
                                    .overlay {
                                        Image(systemName: card.kind.systemImage)
                                            .font(.subheadline.bold())
                                            .foregroundStyle(card.kind.badgeColor)
                                    }
                                    .accessibilityHidden(true)
                                VStack(alignment: .leading, spacing: 2) {
                                    HStack(spacing: 6) {
                                        Text(card.pl).font(.headline)
                                        if card.grammar != nil {
                                            Chip("Gramatyka", color: Theme.grammar)
                                        }
                                    }
                                    if let grammar = card.grammar {
                                        Text(grammar.topic + " · " + card.examplePl)
                                            .font(.subheadline)
                                            .foregroundStyle(.secondary)
                                            .lineLimit(2)
                                    } else {
                                        Text(card.ru + " · " + card.meaningRu)
                                            .font(.subheadline)
                                            .foregroundStyle(.secondary)
                                    }
                                }
                            }
                        }
                    }
                    if cards.next != nil {
                        if moreFailed {
                            Button("Spróbuj ponownie") { moreFailed = false }
                        } else {
                            ProgressView()
                                .frame(maxWidth: .infinity)
                                .task(id: cards.next) { await loadMore() }
                        }
                    }
                } footer: {
                    // With no rows the error shows on the empty screen.
                    if !list.isEmpty { errorText }
                }
            }
            .overlay {
                if list.isEmpty {
                    if cards.query.isEmpty {
                        ContentUnavailableView {
                            Label(collection.emptyTitle, systemImage: collection.emptyIcon)
                        } description: {
                            VStack {
                                Text(collection.emptyDescription)
                                errorText
                            }
                        }
                    } else {
                        ContentUnavailableView {
                            Label("Nic nie znaleziono.", systemImage: "magnifyingglass")
                        } description: {
                            errorText
                        }
                    }
                }
            }
            .refreshable { await load() }
        } else if failed {
            ContentUnavailableView {
                Label("Nie udało się połączyć z serwerem.", systemImage: "wifi.exclamationmark")
            } actions: {
                Button("Spróbuj ponownie") { Task { await load() } }
            }
        } else {
            ProgressView()
        }
    }

    @ViewBuilder private var errorText: some View {
        if let error {
            Text(error).foregroundStyle(.red)
        }
    }

    private func load() async {
        failed = false
        moreFailed = false
        do {
            try await cards.load(query: query, kinds: collection.kinds)
            error = nil
        } catch {
            // The view went away, or the group ID or the search text changed: the load did not fail.
            guard !Task.isCancelled else { return }
            if cards.cards == nil {
                failed = true
            } else {
                self.error = errorMessage(error)
            }
        }
    }

    private func loadMore() async {
        do {
            try await cards.loadMore()
            error = nil
        } catch {
            // The row went away, or the next value changed: the page did not fail.
            guard !Task.isCancelled else { return }
            moreFailed = true
            self.error = errorMessage(error)
        }
    }
}

/// The text for a user with no group.
struct NoGroupView: View {
    var body: some View {
        ContentUnavailableView("Nie należysz do żadnej grupy.", systemImage: "person.3", description: Text("Załóż grupę na karcie „Grupa” lub otwórz link z zaproszenia."))
    }
}
