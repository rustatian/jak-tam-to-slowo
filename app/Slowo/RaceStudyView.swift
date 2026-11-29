import SwiftUI

/// Training screen for an open race: live scoreboard, translation card, answer field, and end-of-race celebration.
struct RaceStudyView: View {
    let profile: Profile
    let races: Races
    let progress: LearningProgress

    @State private var text = ""
    @State private var cardReward: ReviewReward?
    @State private var burst = 0
    @State private var working = false
    @State private var failed = false
    @State private var error: String?
    @State private var visible = false
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.dismiss) private var dismiss
    @FocusState private var focused: Bool

    private struct PollKey: Equatable {
        let groupId: String?
        let raceId: String?
        let active: Bool
    }

    private var canCheck: Bool { fits(text, 500) && !working }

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
        ZStack {
            if let ended = races.endedRace {
                RaceEndedView(race: ended, meId: profile.me?.id) {
                    races.clearEndedRace()
                    dismiss()
                }
            } else if let race = races.current {
                trainingContent(race)
            } else {
                ContentUnavailableView {
                    Label("Te zawody zostały już zakończone.", systemImage: "flag.checkered")
                } actions: {
                    Button { dismiss() } label: {
                        Label("Wróć do zawodów", systemImage: "flag.checkered")
                    }
                    .buttonStyle(SecondaryButtonStyle(tint: Theme.flame, fullWidth: false))
                }
            }
        }
        .groundBackground(mood: .races)
        .navigationTitle("Trening")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if let race = races.current {
                ToolbarItem(placement: .topBarTrailing) {
                    Text("Cel: \(race.target)").font(.subheadline.bold()).foregroundStyle(.secondary).fixedSize()
                }
                .sharedBackgroundVisibility(.hidden)
            }
        }
        .onAppear { visible = true }
        .onDisappear {
            visible = false
            if races.endedRace != nil {
                races.clearEndedRace()
            }
        }
        .onChange(of: profile.me?.groupId) { _, groupId in
            if groupId == nil {
                dismiss()
            }
        }
        .task(id: races.current?.id) {
            if races.current != nil {
                await loadStudy()
            }
        }
        .task(id: races.endedRace?.id) {
            if let ended = races.endedRace,
               ended.status == .finished,
               ended.winnerId != nil,
               ended.winnerId == profile.me?.id {
                progress.recordRaceWin(raceId: ended.id)
            }
        }
        .task(id: PollKey(groupId: profile.me?.groupId, raceId: races.current?.id, active: visible && scenePhase == .active)) {
            guard visible, scenePhase == .active, profile.me?.groupId != nil, races.current != nil else { return }
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(3))
                guard !Task.isCancelled else { return }
                await races.poll()
            }
        }
        .onChange(of: races.card) {
            text = ""
            cardReward = nil
        }
        .sensoryFeedback(.success, trigger: races.review) { _, new in new?.grade == .correct }
        .sensoryFeedback(.warning, trigger: races.review) { _, new in new?.grade == .almost }
        .sensoryFeedback(.error, trigger: races.review) { _, new in new?.grade == .again }
        .sensoryFeedback(.success, trigger: races.endedRace?.id) { _, _ in
            races.endedRace?.status == .finished && races.endedRace?.winnerId == profile.me?.id
        }
    }

    private func trainingContent(_ race: Components.Schemas.Race) -> some View {
        let header: LocalizedStringKey = race.direction == .ruPl ? "Odpowiedź po polsku" : "Odpowiedź po rosyjsku"
        let fieldShape = RoundedRectangle(cornerRadius: 16)
        return ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                RaceScoreboardCard(race: race, meId: profile.me?.id, delta: races.review?.race?.delta)
                if let reward = cardReward, reward.didLevelUp || reward.didCompleteGoal {
                    RewardToastView(reward: reward)
                }
                if let card = races.card {
                    StudyCardView(
                        card: card,
                        direction: race.direction,
                        review: races.review,
                        answer: text,
                        edges: min(2, max(0, (races.queue?.count ?? 1) - 1)),
                        canSwipe: races.review != nil && !working,
                        rewardXP: cardReward?.xp,
                        comboBonus: cardReward?.comboBonus ?? false
                    ) { advance() }
                    .id(card.card.id)
                    .overlay(alignment: .top) {
                        CelebrationBurstView(trigger: burst)
                    }

                    VStack(alignment: .leading, spacing: 6) {
                        Text(header).font(.footnote.bold()).foregroundStyle(.secondary)
                        TextField(header, text: fieldText)
                            .autocorrectionDisabled()
                            .textInputAutocapitalization(.never)
                            .disabled(working || races.review != nil)
                            .onSubmit { if canCheck { send(text) } }
                            .focused($focused)
                            .padding(.horizontal, 16)
                            .frame(minHeight: 56)
                            .background(Theme.surface, in: fieldShape)
                            .overlay { fieldShape.strokeBorder(focused ? Theme.flame : Theme.line, lineWidth: 2) }
                            .onTapGesture { focused = true }
                    }

                    if races.review == nil {
                        Button { send(text) } label: {
                            Label("Sprawdź", systemImage: "bolt.fill")
                        }
                        .buttonStyle(PrimaryButtonStyle(tint: Theme.flame))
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
                        Button { advance() } label: {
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
                } else if races.queue != nil {
                    ContentUnavailableView {
                        Label("Brak słówek do zawodów.", systemImage: "books.vertical")
                    } description: {
                        Text("Dodaj słówka na karcie „Dodaj”, aby zacząć.")
                    }
                    .padding(.top, 24)
                } else if failed {
                    ContentUnavailableView {
                        Label("Nie udało się połączyć z serwerem.", systemImage: "wifi.exclamationmark")
                    } actions: {
                        Button { Task { await loadStudy() } } label: {
                            Label("Spróbuj ponownie", systemImage: "arrow.clockwise")
                        }
                        .buttonStyle(SecondaryButtonStyle(tint: Theme.flame, fullWidth: false))
                    }
                    .padding(.top, 24)
                } else {
                    ProgressView().frame(maxWidth: .infinity).padding(.top, 32)
                }
            }
            .padding(16)
            .animation(.spring(duration: 0.35, bounce: 0.25), value: cardReward)
        }
        .refreshable {
            await races.poll()
            await loadStudy()
        }
    }

    private var nextButtonTint: Color {
        switch races.review?.grade {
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

    private func loadStudy() async {
        failed = false
        do {
            try await races.loadStudy()
            error = nil
        } catch {
            guard !Task.isCancelled else { return }
            if races.endedRace != nil {
                return
            }
            if races.queue == nil {
                failed = true
            } else {
                self.error = errorMessage(error)
            }
        }
    }

    private func send(_ answer: String) {
        error = nil
        working = true
        Task {
            defer { working = false }
            do {
                try await races.answer(answer)
                if let grade = races.review?.grade {
                    let reward = progress.recordReview(grade: grade)
                    cardReward = reward
                    if reward.didCompleteGoal || reward.didLevelUp || (reward.combo >= 3 && reward.combo.isMultiple(of: 3)) {
                        burst += 1
                    }
                }
            } catch {
                if races.endedRace == nil {
                    self.error = errorMessage(error)
                }
            }
        }
    }

    private func advance() {
        races.nextCard()
        if races.card == nil, races.current != nil {
            Task { await loadStudy() }
        }
    }
}

/// Compact scoreboard card shown at the top of race training.
private struct RaceScoreboardCard: View {
    let race: Components.Schemas.Race
    let meId: String?
    let delta: Int?

    private var topScore: Int {
        race.participants.map(\.score).max() ?? 0
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Chip(race.directionBadge, color: Theme.accent, systemImage: "arrow.left.arrow.right")
                Spacer()
                if let delta {
                    deltaBadge(delta)
                } else if race.isWaiting {
                    Chip("Czekamy", color: Theme.almost, systemImage: "hourglass")
                } else {
                    HStack(spacing: 4) {
                        LiveDotView()
                        Text("Na żywo")
                            .font(.caption.bold())
                            .foregroundStyle(Theme.good)
                    }
                }
            }
            ForEach(Array(race.participants.enumerated()), id: \.element.id) { index, participant in
                RaceProgressBarRow(
                    participant: participant,
                    isMe: participant.userId == meId,
                    target: race.target,
                    isWinner: race.winnerId != nil && participant.userId == race.winnerId,
                    isLeader: topScore > 0 && participant.score == topScore,
                    rank: topScore > 0 ? index + 1 : nil
                )
            }
            if race.isWaiting {
                Text("Czekamy na drugą osobę. Punkty zaczną się liczyć po dołączeniu.")
                    .font(.footnote)
                    .foregroundStyle(.secondary)
            }
        }
        .cardStyle()
    }

    private func deltaBadge(_ value: Int) -> some View {
        let label = value > 0 ? "+\(value) pkt" : "\(value) pkt"
        let color: Color = value > 0 ? Theme.good : (value < 0 ? Theme.miss : .secondary)
        return Text(verbatim: label)
            .font(.caption.bold())
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .background(color.opacity(0.15), in: Capsule())
    }
}

/// Summary shown when a race finishes or is cancelled while the learner is training.
private struct RaceEndedView: View {
    let race: Components.Schemas.Race
    let meId: String?
    let done: () -> Void

    @State private var burst = 0

    private var didWin: Bool {
        race.status == .finished && race.winnerId != nil && race.winnerId == meId
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                heroCard

                VStack(alignment: .leading, spacing: 12) {
                    Text("Wyniki").font(.headline)
                    ForEach(Array(race.participants.enumerated()), id: \.element.id) { index, participant in
                        RaceProgressBarRow(
                            participant: participant,
                            isMe: participant.userId == meId,
                            target: race.target,
                            isWinner: race.winnerId != nil && participant.userId == race.winnerId,
                            rank: index + 1
                        )
                    }
                }
                .cardStyle()

                Button(action: done) {
                    Label("Wróć do zawodów", systemImage: "flag.checkered")
                }
                .buttonStyle(PrimaryButtonStyle(tint: didWin ? Theme.good : Theme.accent))
            }
            .padding(16)
        }
        .onAppear {
            if didWin {
                burst += 1
            }
        }
    }

    @ViewBuilder
    private var heroCard: some View {
        if didWin {
            let shape = RoundedRectangle(cornerRadius: 24)
            VStack(spacing: 10) {
                ZStack {
                    CelebrationBurstView(trigger: burst)
                    Circle()
                        .fill(.white.opacity(0.22))
                        .frame(width: 72, height: 72)
                    Image(systemName: "trophy.fill")
                        .font(.system(size: 34, weight: .bold))
                        .foregroundStyle(.white)
                }
                Text(title)
                    .font(.title2.bold())
                    .foregroundStyle(.white)
                    .multilineTextAlignment(.center)
                if let subtitle {
                    Text(subtitle)
                        .font(.subheadline.weight(.medium))
                        .foregroundStyle(.white.opacity(0.92))
                        .multilineTextAlignment(.center)
                }
                HStack(spacing: 5) {
                    Image(systemName: "star.fill")
                        .font(.caption.bold())
                        .foregroundStyle(Theme.gold)
                    Text(verbatim: "+\(LearningProgress.raceWinBonusXP) XP za wygraną")
                        .font(.caption.bold())
                        .foregroundStyle(.white)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 5)
                .background(.white.opacity(0.2), in: Capsule())
            }
            .padding(.horizontal, 20)
            .padding(.vertical, 24)
            .frame(maxWidth: .infinity)
            .background(Theme.victoryGradient, in: shape)
            .background {
                shape.fill(Theme.good.mix(with: .black, by: 0.32)).offset(y: 6)
            }
            .padding(.bottom, 6)
        } else {
            VStack(spacing: 10) {
                Image(systemName: race.status == .finished ? "trophy.fill" : "flag.slash")
                    .font(.system(size: 44))
                    .foregroundStyle(race.status == .finished ? Theme.gold : Theme.accent)
                Text(title)
                    .font(.title2.bold())
                    .multilineTextAlignment(.center)
                if let subtitle {
                    Text(subtitle)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                }
            }
            .frame(maxWidth: .infinity)
            .cardStyle()
        }
    }

    private var title: String {
        switch race.status {
        case .finished:
            didWin ? "Wygrywasz zawody!" : "Zawody zakończone"
        case .cancelled:
            "Zawody zostały anulowane"
        case .open:
            "Zawody zakończone"
        }
    }

    private var subtitle: String? {
        guard race.status == .finished, let winner = race.winnerDisplayName(meId: meId) else { return nil }
        return didWin ? "Cel \(race.target) pkt osiągnięty." : "Zwycięzca: \(winner)"
    }
}

/// One participant row with optional podium medal, avatar badge, name, score fraction, and animated gradient progress bar.
struct RaceProgressBarRow: View {
    let participant: Components.Schemas.RaceParticipant
    let isMe: Bool
    let target: Int
    let isWinner: Bool
    var isLeader: Bool = false
    var rank: Int? = nil

    private var fraction: Double {
        guard target > 0 else { return 0 }
        return min(1, max(0, Double(participant.score) / Double(target)))
    }

    var body: some View {
        HStack(spacing: 10) {
            if let rank, (1...3).contains(rank), participant.score > 0 || isWinner {
                MedalBadge(rank: rank)
            }
            AvatarBadge(name: participant.label, size: 30, isLeader: isWinner || isLeader)
            VStack(alignment: .leading, spacing: 5) {
                HStack(spacing: 6) {
                    Text(participant.label)
                        .font(isMe ? .subheadline.bold() : .subheadline)
                        .lineLimit(1)
                    if isMe {
                        Text("Ty")
                            .font(.caption2.bold())
                            .foregroundStyle(Theme.accent)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(Theme.accent.opacity(0.14), in: Capsule())
                    }
                    Spacer()
                    Text(verbatim: "\(participant.score)/\(target)")
                        .font(.subheadline.bold().monospacedDigit())
                        .foregroundStyle(isWinner ? Theme.good : .primary)
                        .contentTransition(.numericText())
                }
                GeometryReader { proxy in
                    let fillWidth = fraction > 0 ? max(8, proxy.size.width * fraction) : 0
                    ZStack(alignment: .leading) {
                        Capsule().fill(Theme.line.opacity(0.65))
                        if fillWidth > 0 {
                            Capsule()
                                .fill(barGradient)
                                .frame(width: fillWidth)
                                .animation(.spring(duration: 0.45, bounce: 0.2), value: fraction)
                        }
                    }
                }
                .frame(height: 8)
            }
        }
    }

    private var barGradient: LinearGradient {
        if isWinner {
            return Theme.victoryGradient
        }
        if isMe {
            return Theme.heroGradient
        }
        return LinearGradient(
            colors: [Theme.waiting.mix(with: .white, by: 0.1), Theme.waiting],
            startPoint: .leading,
            endPoint: .trailing
        )
    }
}
