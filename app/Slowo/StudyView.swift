import SwiftUI

/// The card of the study queue (a translation card or a grammar card) with the motivation bar, queue strip, answer field, and end-of-session celebration.
struct StudyView: View {
    let profile: Profile
    let study: Study
    let progress: LearningProgress
    var openRaces: () -> Void = {}
    var openAdd: () -> Void = {}

    @State private var text = ""
    @State private var reviewDirection: Components.Schemas.Direction?
    @State private var cardReward: ReviewReward?
    @State private var burst = 0
    @State private var sendToken = 0
    @State private var working = false
    @State private var failed = false
    @State private var error: String?
    @Environment(\.scenePhase) private var scenePhase
    @FocusState private var focused: Bool

    /// The condition of "Sprawdź" and of the Return key. An empty answer counts as a miss, so only "Pokaż odpowiedź" sends it.
    private var canCheck: Bool { fits(text, 500) && !working }

    /// The text of the field. An edit of the learner removes the error.
    /// The field also calls the setter when it gets the focus, with the same text.
    private var fieldText: Binding<String> {
        Binding {
            text
        } set: {
            if $0 != text {
                error = nil
            }
            text = $0
        }
    }

    var body: some View {
        // The ZStack keeps one identity for all states, so a change of the state does not start the task again,
        // and the modifiers on it also see the changes that occur while a branch does not show.
        ZStack {
            if profile.me?.groupId == nil {
                NoGroupView()
            } else {
                content
            }
        }
        .groundBackground(mood: .study)
        .navigationTitle("Nauka")
        .toolbar {
            if study.card != nil, let due = study.due {
                ToolbarItem(placement: .topBarTrailing) {
                    // With no glass background the bar cuts the text to its minimum width.
                    Text("\(due) w kolejce").font(.subheadline.bold()).foregroundStyle(.secondary).fixedSize()
                }
                // Plain text: the glass background of a bar item is for a control.
                .sharedBackgroundVisibility(.hidden)
            }
        }
        .task(id: profile.me?.groupId) {
            progress.refreshDay()
            await load()
        }
        .onChange(of: scenePhase) { _, phase in
            // Cards become due while the app is in the background.
            if phase == .active {
                progress.refreshDay()
                Task { await load() }
            }
        }
        // This write does not use the binding of the field, so the error of a 404 or a 409 stays with the next card.
        .onChange(of: study.card) {
            text = ""
            reviewDirection = nil
            cardReward = nil
        }
        .sensoryFeedback(.success, trigger: study.review) { _, new in new?.grade == .correct }
        .sensoryFeedback(.warning, trigger: study.review) { _, new in new?.grade == .almost }
        .sensoryFeedback(.error, trigger: study.review) { _, new in new?.grade == .again }
    }

    @ViewBuilder private var content: some View {
        if let card = study.card, let direction = profile.me?.direction {
            form(card, direction)
        } else if study.queue != nil {
            if let nextDueAt = study.nextDueAt {
                AllDoneCelebrationView(
                    progress: progress,
                    nextDueAt: nextDueAt,
                    error: error,
                    onOpenRaces: openRaces,
                    onOpenAdd: openAdd
                )
                .refreshable { await load() }
            } else if study.isRefreshing {
                ProgressView()
            } else {
                ThemedList(mood: nil) {}
                    .overlay {
                        ContentUnavailableView {
                            Label("Dodaj słówko, aby zacząć.", systemImage: "books.vertical")
                        } description: {
                            errorText
                        } actions: {
                            Button(action: openAdd) {
                                Label("Dodaj pierwsze słówko", systemImage: "plus.circle.fill")
                            }
                            .buttonStyle(PrimaryButtonStyle())
                            .frame(maxWidth: 260)
                        }
                    }
                    .refreshable { await load() }
            }
        } else if failed {
            ContentUnavailableView {
                Label("Nie udało się połączyć z serwerem.", systemImage: "wifi.exclamationmark")
            } actions: {
                Button { Task { await load() } } label: {
                    Label("Spróbuj ponownie", systemImage: "arrow.clockwise")
                }
                .buttonStyle(SecondaryButtonStyle(fullWidth: false))
            }
        } else {
            ProgressView()
        }
    }

    private func form(_ card: Components.Schemas.StudyCard, _ direction: Components.Schemas.Direction) -> some View {
        let shownDirection = study.review == nil ? direction : (reviewDirection ?? direction)
        let grammar = card.card.grammar
        // The answer of a grammar card is a Polish form in both directions.
        let header: LocalizedStringKey = grammar != nil || shownDirection == .ruPl ? "Odpowiedź po polsku" : "Odpowiedź po rosyjsku"
        let strip = QueueStrip(card: card, grade: study.review?.grade, queue: study.queue ?? [], due: study.due ?? 0)
        let fieldShape = RoundedRectangle(cornerRadius: 16)
        return ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                MotivationHeaderCard(progress: progress)
                if let reward = cardReward, reward.didLevelUp || reward.didCompleteGoal {
                    RewardToastView(reward: reward)
                }
                QueueStripView(strip: strip)
                StudyCardView(
                    card: card,
                    direction: shownDirection,
                    review: study.review,
                    answer: text,
                    edges: min(2, strip.segments.count - 1 + strip.more),
                    canSwipe: study.review != nil && !working,
                    rewardXP: cardReward?.xp,
                    comboBonus: cardReward?.comboBonus ?? false
                ) { study.next() }
                // A new card starts with new view state.
                .id(card.card.id)
                .overlay(alignment: .top) {
                    CelebrationBurstView(trigger: burst)
                }
                if study.review != nil, let grammar {
                    VStack(alignment: .leading, spacing: 8) {
                        Text(grammar.topic).font(.headline)
                        GrammarRuleBody(grammar: grammar)
                    }
                    .cardStyle()
                    if let table = grammar.table {
                        VStack(alignment: .leading, spacing: 8) {
                            Text(table.title).font(.headline)
                            GrammarTableView(table: table)
                        }
                        .cardStyle()
                    }
                }
                VStack(alignment: .leading, spacing: 6) {
                    Text(header).font(.footnote.bold()).foregroundStyle(.secondary)
                    TextField(header, text: fieldText)
                        .autocorrectionDisabled()
                        .textInputAutocapitalization(.never)
                        .disabled(working || study.review != nil)
                        .onSubmit { if canCheck { send(text) } }
                        .focused($focused)
                        .padding(.horizontal, 16)
                        .frame(minHeight: 56)
                        .background(Theme.surface, in: fieldShape)
                        .overlay { fieldShape.strokeBorder(focused ? Theme.accent : Theme.line, lineWidth: 2) }
                        // The text field has the height of one line. A tap on the other area of the box also gives the focus.
                        .onTapGesture { focused = true }
                }
                if study.review == nil {
                    Button { send(text) } label: {
                        Label("Sprawdź", systemImage: "checkmark.circle.fill")
                    }
                    .buttonStyle(PrimaryButtonStyle())
                    .disabled(!canCheck)

                    Button {
                        text = ""
                        send("")
                    } label: {
                        Label("Pokaż odpowiedź", systemImage: "lightbulb.fill")
                    }
                    .buttonStyle(SecondaryButtonStyle(tint: Theme.idiom))
                    .disabled(working)

                    if working {
                        ProgressView("Sprawdzanie odpowiedzi…").frame(maxWidth: .infinity)
                    }
                } else {
                    Button { study.next() } label: {
                        Label("Dalej", systemImage: "arrow.right.circle.fill")
                    }
                    .buttonStyle(PrimaryButtonStyle(tint: nextButtonTint))
                    .disabled(working)
                    Label("Możesz też przesunąć fiszkę", systemImage: "arrow.left.arrow.right")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity)
                }
                errorText
            }
            .padding(16)
            .animation(.spring(duration: 0.35, bounce: 0.25), value: cardReward)
        }
        .refreshable { await load() }
    }

    private var nextButtonTint: Color {
        switch study.review?.grade {
        case .correct: Theme.good
        case .almost: Theme.flame
        case .again, nil: Theme.accent
        }
    }

    @ViewBuilder private var errorText: some View {
        if let error {
            Text(error).foregroundStyle(.red)
        }
    }

    private func load() async {
        failed = false
        do {
            try await study.load()
            error = nil
        } catch {
            // The view went away or the group ID changed: the load did not fail.
            guard !Task.isCancelled else { return }
            if study.queue == nil {
                failed = true
            } else {
                self.error = errorMessage(error)
            }
        }
    }

    /// Sends the answer to the card on screen and refreshes the queue in the background once the review returns.
    private func send(_ answer: String) {
        error = nil
        reviewDirection = profile.me?.direction
        sendToken &+= 1
        let token = sendToken
        working = true
        Task {
            defer {
                if sendToken == token {
                    working = false
                }
            }
            do {
                try await study.submitAnswer(answer)
                if let grade = study.review?.grade {
                    let reward = progress.recordReview(grade: grade)
                    cardReward = reward
                    if reward.didCompleteGoal || reward.didLevelUp || (reward.combo >= 3 && reward.combo.isMultiple(of: 3)) {
                        burst += 1
                    }
                }
                if study.review != nil {
                    Task { await study.refreshAfterAnswer() }
                }
            } catch {
                self.error = errorMessage(error)
            }
        }
    }
}

/// The text of the next review on the "all done" state. A no-break space keeps the time on the line of its preposition.
func nextReviewText(_ nextDueAt: Date) -> String {
    var text = "Następna powtórka: " + nextDueAt.formatted(.dateTime.day().month(.wide).hour().minute().locale(Locale(identifier: "pl_PL")))
    if let space = text.lastIndex(of: " ") {
        text.replaceSubrange(space...space, with: "\u{00A0}")
    }
    return text
}
