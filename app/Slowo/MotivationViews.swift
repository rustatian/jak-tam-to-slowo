import SwiftUI

/// Compact gamified dashboard shown above the study queue: daily goal ring, level XP bar, streak flame, and live combo.
struct MotivationHeaderCard: View {
    let progress: LearningProgress

    var body: some View {
        let info = progress.levelInfo
        let shape = RoundedRectangle(cornerRadius: 20)
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 12) {
                goalRing

                VStack(alignment: .leading, spacing: 5) {
                    HStack(spacing: 6) {
                        Text("Poziom \(info.level)")
                            .font(.subheadline.bold())
                        Text(verbatim: "· \(info.title)")
                            .font(.caption.weight(.semibold))
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                        Spacer(minLength: 4)
                        HStack(spacing: 3) {
                            Image(systemName: "star.fill")
                                .font(.caption2)
                                .foregroundStyle(Theme.gold)
                            Text(verbatim: "\(progress.totalXP) XP")
                                .font(.caption.bold().monospacedDigit())
                                .foregroundStyle(.secondary)
                                .contentTransition(.numericText())
                        }
                    }

                    xpBar(progress: info.progress)
                }

                streakPill
            }

            if progress.currentCombo >= 2 {
                HStack(spacing: 6) {
                    Image(systemName: "bolt.fill")
                        .font(.caption.bold())
                        .foregroundStyle(Theme.flame)
                    Text("Seria \(progress.currentCombo)×")
                        .font(.caption.bold())
                        .contentTransition(.numericText())
                    if progress.currentCombo >= 3 {
                        Text("+5 XP bonus")
                            .font(.caption2.bold())
                            .foregroundStyle(.white)
                            .padding(.horizontal, 7)
                            .padding(.vertical, 2)
                            .background(Theme.flameGradient, in: Capsule())
                    }
                    Spacer()
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 6)
                .background(Theme.flame.opacity(0.12), in: Capsule())
                .transition(.scale(scale: 0.92).combined(with: .opacity))
            }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 12)
        .background(Theme.surface, in: shape)
        .overlay {
            shape.strokeBorder(progress.isGoalMet ? Theme.good.opacity(0.65) : Theme.line, lineWidth: 1.5)
        }
        .background {
            shape.fill((progress.isGoalMet ? Theme.good : Theme.line).mix(with: .black, by: 0.2)).offset(y: 3)
        }
        .padding(.bottom, 3)
        .animation(.spring(duration: 0.35, bounce: 0.25), value: progress.currentCombo)
        .animation(.spring(duration: 0.35, bounce: 0.25), value: progress.isGoalMet)
        .animation(.spring(duration: 0.35, bounce: 0.2), value: progress.totalXP)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(accessibilitySummary(info))
    }

    private var goalRing: some View {
        ZStack {
            ProgressRingView(
                progress: progress.goalProgress,
                lineWidth: 5,
                gradient: progress.isGoalMet ? Theme.victoryGradient : Theme.heroGradient
            )
            if progress.isGoalMet {
                Image(systemName: "checkmark")
                    .font(.caption.bold())
                    .foregroundStyle(Theme.good)
            } else {
                Text(verbatim: "\(progress.todayCount)/\(progress.dailyGoal)")
                    .font(.system(size: 10, weight: .bold, design: .rounded).monospacedDigit())
                    .contentTransition(.numericText())
                    .minimumScaleFactor(0.7)
                    .lineLimit(1)
                    .padding(.horizontal, 3)
            }
        }
        .frame(width: 44, height: 44)
    }

    private func xpBar(progress value: Double) -> some View {
        GeometryReader { proxy in
            let width = max(6, proxy.size.width * min(1, max(0, value)))
            ZStack(alignment: .leading) {
                Capsule().fill(Theme.line.opacity(0.7))
                Capsule()
                    .fill(Theme.goldGradient)
                    .frame(width: width)
                    .animation(.spring(duration: 0.5, bounce: 0.2), value: value)
            }
        }
        .frame(height: 7)
    }

    private var streakPill: some View {
        HStack(spacing: 4) {
            Image(systemName: "flame.fill")
                .font(.caption.bold())
                .foregroundStyle(progress.isActiveToday ? .white : Theme.flame)
            Text(verbatim: "\(progress.streakDays)")
                .font(.subheadline.bold().monospacedDigit())
                .foregroundStyle(progress.isActiveToday ? .white : .primary)
                .contentTransition(.numericText())
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 7)
        .background {
            if progress.isActiveToday {
                Capsule().fill(Theme.flameGradient)
            } else {
                Capsule().fill(Theme.line.opacity(0.5))
            }
        }
    }

    private func accessibilitySummary(_ info: LevelInfo) -> String {
        var parts = [
            "Poziom \(info.level), \(info.title).",
            "Dziś \(progress.todayCount) z \(progress.dailyGoal) fiszek.",
            "Seria dni: \(progress.streakDays).",
            "Łącznie \(progress.totalXP) XP.",
        ]
        if progress.currentCombo >= 2 {
            parts.append("Seria poprawnych odpowiedzi: \(progress.currentCombo).")
        }
        return parts.joined(separator: " ")
    }
}

/// Celebratory banner shown right after reaching the daily goal or leveling up.
struct RewardToastView: View {
    let reward: ReviewReward

    var body: some View {
        let isLevelUp = reward.didLevelUp
        let shape = RoundedRectangle(cornerRadius: 18)
        let gradient = isLevelUp ? Theme.heroGradient : Theme.victoryGradient
        let edgeColor = isLevelUp ? Theme.accent : Theme.good
        HStack(spacing: 12) {
            Image(systemName: isLevelUp ? "star.circle.fill" : "checkmark.seal.fill")
                .font(.title2)
                .foregroundStyle(.white)
            VStack(alignment: .leading, spacing: 2) {
                Text(isLevelUp ? "Nowy poziom \(reward.level)!" : "Cel dnia osiągnięty!")
                    .font(.headline)
                    .foregroundStyle(.white)
                Text(isLevelUp ? "Ranga: \(reward.rankTitle)" : "Świetna konsekwencja w nauce!")
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.white.opacity(0.92))
            }
            Spacer()
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 11)
        .background(gradient, in: shape)
        .background {
            shape.fill(edgeColor.mix(with: .black, by: 0.3)).offset(y: 3)
        }
        .padding(.bottom, 3)
        .transition(.move(edge: .top).combined(with: .opacity))
    }
}

/// Rich end-of-queue celebration and stats summary shown when no cards are currently due.
struct AllDoneCelebrationView: View {
    let progress: LearningProgress
    let nextDueAt: Date
    let error: String?
    let onOpenRaces: () -> Void
    let onOpenAdd: () -> Void

    @State private var burst = 0

    var body: some View {
        let info = progress.levelInfo
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                heroCard
                statsRow
                levelCard(info)
                BadgesShelfView(progress: progress)
                nextReviewPill

                VStack(spacing: 10) {
                    Button {
                        onOpenRaces()
                    } label: {
                        Label("Przejdź do zawodów", systemImage: "flag.checkered")
                    }
                    .buttonStyle(PrimaryButtonStyle(tint: Theme.flame))

                    Button {
                        onOpenAdd()
                    } label: {
                        Label("Dodaj nowe słówko", systemImage: "plus.circle.fill")
                    }
                    .buttonStyle(SecondaryButtonStyle(tint: Theme.accent))
                }

                if let error {
                    Text(error).foregroundStyle(.red)
                }
            }
            .padding(16)
        }
        .onAppear {
            burst += 1
        }
    }

    private var heroCard: some View {
        let shape = RoundedRectangle(cornerRadius: 24)
        return VStack(spacing: 10) {
            ZStack {
                CelebrationBurstView(trigger: burst)
                Circle()
                    .fill(.white.opacity(0.22))
                    .frame(width: 72, height: 72)
                Image(systemName: progress.isGoalMet ? "trophy.fill" : "sparkles")
                    .font(.system(size: 34, weight: .bold))
                    .foregroundStyle(.white)
            }
            Text("Na dziś wszystko gotowe!")
                .font(.title2.bold())
                .foregroundStyle(.white)
                .multilineTextAlignment(.center)
            Text(progress.isGoalMet ? "Cel dnia osiągnięty — świetna robota!" : "Wszystkie zaległe fiszki zostały powtórzone.")
                .font(.subheadline.weight(.medium))
                .foregroundStyle(.white.opacity(0.92))
                .multilineTextAlignment(.center)
        }
        .padding(.horizontal, 20)
        .padding(.vertical, 24)
        .frame(maxWidth: .infinity)
        .background(Theme.victoryGradient, in: shape)
        .background {
            shape.fill(Theme.good.mix(with: .black, by: 0.32)).offset(y: 6)
        }
        .padding(.bottom, 6)
    }

    private var statsRow: some View {
        HStack(spacing: 10) {
            statTile(
                icon: "checkmark.circle.fill",
                color: Theme.accent,
                value: "\(progress.todayCount)/\(progress.dailyGoal)",
                label: "Dziś"
            )
            statTile(
                icon: "target",
                color: Theme.good,
                value: progress.accuracyPercent.map { "\($0)%" } ?? "—",
                label: "Skuteczność"
            )
            statTile(
                icon: "flame.fill",
                color: Theme.flame,
                value: "\(progress.streakDays)",
                label: streakWord(progress.streakDays)
            )
        }
    }

    private func statTile(icon: String, color: Color, value: String, label: String) -> some View {
        let shape = RoundedRectangle(cornerRadius: 18)
        return VStack(spacing: 6) {
            Image(systemName: icon)
                .font(.title3)
                .foregroundStyle(color)
            Text(verbatim: value)
                .font(.title3.bold().monospacedDigit())
            Text(label)
                .font(.caption.weight(.medium))
                .foregroundStyle(.secondary)
                .lineLimit(1)
        }
        .padding(.vertical, 14)
        .padding(.horizontal, 8)
        .frame(maxWidth: .infinity)
        .background(Theme.surface, in: shape)
        .overlay { shape.strokeBorder(Theme.line, lineWidth: 1.5) }
        .background { shape.fill(Theme.line.mix(with: .black, by: 0.2)).offset(y: 4) }
        .padding(.bottom, 4)
    }

    private func levelCard(_ info: LevelInfo) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Poziom \(info.level) · \(info.title)")
                        .font(.headline)
                    Text("Do kolejnego poziomu: \(max(0, info.xpForNext - info.xpInLevel)) XP")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }
                Spacer()
                if progress.sessionXP > 0 {
                    Chip("+\(progress.sessionXP) XP", color: Theme.gold, systemImage: "star.fill")
                } else {
                    Chip("\(progress.totalXP) XP", color: Theme.gold, systemImage: "star.fill")
                }
            }
            GeometryReader { proxy in
                let width = max(8, proxy.size.width * info.progress)
                ZStack(alignment: .leading) {
                    Capsule().fill(Theme.line.opacity(0.7))
                    Capsule().fill(Theme.goldGradient).frame(width: width)
                }
            }
            .frame(height: 10)
        }
        .cardStyle()
    }

    private var nextReviewPill: some View {
        HStack(spacing: 8) {
            Image(systemName: "clock.badge.checkmark")
                .foregroundStyle(Theme.accent)
            Text(nextReviewText(nextDueAt))
                .font(.footnote.weight(.medium))
                .foregroundStyle(.secondary)
            Spacer()
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .background(Theme.surface, in: RoundedRectangle(cornerRadius: 14))
        .overlay { RoundedRectangle(cornerRadius: 14).strokeBorder(Theme.line, lineWidth: 1.5) }
    }

    private func streakWord(_ days: Int) -> String {
        days == 1 ? "Dzień serii" : "Dni serii"
    }
}

/// Compact learner progress overview used in SettingsView.
struct ProgressSummaryCard: View {
    let progress: LearningProgress

    var body: some View {
        let info = progress.levelInfo
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 12) {
                Circle()
                    .fill(Theme.heroGradient)
                    .frame(width: 44, height: 44)
                    .overlay {
                        Text(verbatim: "\(info.level)")
                            .font(.headline.bold().monospacedDigit())
                            .foregroundStyle(.white)
                    }
                    .accessibilityHidden(true)

                VStack(alignment: .leading, spacing: 2) {
                    Text("Poziom \(info.level) · \(info.title)")
                        .font(.headline)
                    Text("\(progress.totalXP) XP · Dziś \(progress.todayCount)/\(progress.dailyGoal)")
                        .font(.footnote)
                        .foregroundStyle(.secondary)
                }

                Spacer()

                HStack(spacing: 4) {
                    Image(systemName: "flame.fill")
                        .foregroundStyle(Theme.flame)
                    Text(verbatim: "\(progress.streakDays)")
                        .font(.subheadline.bold().monospacedDigit())
                }
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(Theme.flame.opacity(0.14), in: Capsule())
            }

            GeometryReader { proxy in
                let width = max(8, proxy.size.width * info.progress)
                ZStack(alignment: .leading) {
                    Capsule().fill(Theme.line.opacity(0.7))
                    Capsule().fill(Theme.goldGradient).frame(width: width)
                }
            }
            .frame(height: 7)
        }
        .padding(.vertical, 4)
    }
}

/// Horizontal showcase of achievement badges shown in the celebration screen and Settings.
struct BadgesShelfView: View {
    let progress: LearningProgress
    var compact: Bool = false

    var body: some View {
        let content = VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("Odznaki")
                    .font(compact ? .subheadline.bold() : .headline)
                Spacer()
                Text(verbatim: "\(progress.unlockedBadgeCount)/\(progress.badges.count)")
                    .font(.caption.bold().monospacedDigit())
                    .foregroundStyle(.secondary)
            }
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 10) {
                    ForEach(progress.badges) { badge in
                        badgeTile(badge)
                    }
                }
                .padding(.vertical, 2)
            }
        }
        if compact {
            content.padding(.vertical, 4)
        } else {
            content.cardStyle()
        }
    }

    private func badgeTile(_ badge: AchievementBadge) -> some View {
        let shape = RoundedRectangle(cornerRadius: 16)
        return VStack(spacing: 6) {
            ZStack {
                if badge.unlocked {
                    Circle().fill(gradient(for: badge.id))
                } else {
                    Circle().fill(Theme.line.opacity(0.45))
                }
                Image(systemName: badge.unlocked ? badge.systemImage : "lock.fill")
                    .font(.subheadline.bold())
                    .foregroundStyle(badge.unlocked ? .white : .secondary)
            }
            .frame(width: 40, height: 40)

            Text(badge.title)
                .font(.caption.bold())
                .foregroundStyle(badge.unlocked ? .primary : .secondary)
                .lineLimit(1)

            Text(badge.subtitle)
                .font(.caption2)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .lineLimit(2)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 10)
        .frame(width: 112)
        .background(badge.unlocked ? Theme.ground.opacity(0.55) : Theme.ground.opacity(0.28), in: shape)
        .overlay {
            shape.strokeBorder(badge.unlocked ? Theme.line : Theme.line.opacity(0.55), lineWidth: 1)
        }
        .opacity(badge.unlocked ? 1 : 0.72)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("\(badge.title): \(badge.subtitle). \(badge.unlocked ? "Zdobyta" : "Zablokowana").")
    }

    private func gradient(for id: String) -> LinearGradient {
        switch id {
        case "first_review": Theme.heroGradient
        case "daily_goal": Theme.victoryGradient
        case "streak_3": Theme.flameGradient
        case "combo_5": Theme.flameGradient
        case "race_win": Theme.heroGradient
        case "xp_100": Theme.idiomGradient
        default: Theme.heroGradient
        }
    }
}

#if DEBUG
#Preview("Nauka — nowoczesny ekran") {
    let suite = "slowo.preview.readme"
    let defaults = UserDefaults(suiteName: suite)!
    defaults.removePersistentDomain(forName: suite)
    let today = Calendar.current.dateComponents([.year, .month, .day], from: Date())
    let todayKey = String(format: "%04d-%02d-%02d", today.year ?? 2026, today.month ?? 11, today.day ?? 29)
    let seedJSON = """
    {
        "totalXP": 320,
        "dailyGoal": 10,
        "storedStreak": 5,
        "bestStreak": 5,
        "lastActiveDay": "\(todayKey)",
        "todayDay": "\(todayKey)",
        "todayCount": 4,
        "todayCorrect": 4,
        "todayXP": 45,
        "totalReviews": 42,
        "goalsMetCount": 3,
        "allTimeBestCombo": 6,
        "rewardedRaceIDs": ["r1"]
    }
    """
    defaults.set(Data(seedJSON.utf8), forKey: "slowo.progress.preview")
    let progress = LearningProgress(defaults: defaults)
    progress.bind(userId: "preview")
    _ = progress.recordReview(grade: .correct)
    _ = progress.recordReview(grade: .correct)
    let reward = progress.recordReview(grade: .correct)

    let idiomCard = Components.Schemas.Card(
        id: "preview-idiom",
        kind: .idiom,
        pl: "Prosto z mostu",
        ru: "Прямо, без обиняков",
        examplePl: "Powiedział mi to prosto z mostu.",
        exampleRu: "Он сказал мне это прямо, без обиняков.",
        meaningRu: "откровенно, без намёков",
        alternativesPl: ["Bez ogródek"],
        alternativesRu: []
    )
    let studyCard = Components.Schemas.StudyCard(card: idiomCard, progressVersion: 1, correct: 2, incorrect: 0)
    let next1 = Components.Schemas.StudyCard(
        card: Components.Schemas.Card(
            id: "p2", kind: .translation, pl: "Słówko", ru: "Слово",
            examplePl: "Nowe słówko.", exampleRu: "Новое слово.",
            meaningRu: "слово", alternativesPl: [], alternativesRu: []
        ),
        progressVersion: 0, correct: 0, incorrect: 0
    )
    let next2 = Components.Schemas.StudyCard(
        card: Components.Schemas.Card(
            id: "p3", kind: .translation, pl: "Wiatr", ru: "Ветер",
            examplePl: "Silny wiatr.", exampleRu: "Сильный ветер.",
            meaningRu: "ветер", alternativesPl: [], alternativesRu: []
        ),
        progressVersion: 0, correct: 0, incorrect: 1
    )
    let strip = QueueStrip(card: studyCard, grade: .correct, queue: [next1, next2, next1, next1, next1], due: 6)
    let review = Components.Schemas.Review(grade: .correct, correction: "Prosto z mostu", explanation: nil)
    let fieldShape = RoundedRectangle(cornerRadius: 16)

    return TabView {
        Tab("Nauka", systemImage: "graduationcap") {
            NavigationStack {
                ScrollView {
                    VStack(alignment: .leading, spacing: 14) {
                        MotivationHeaderCard(progress: progress)
                        QueueStripView(strip: strip)
                        StudyCardView(
                            card: studyCard,
                            direction: .ruPl,
                            review: review,
                            answer: "prosto z mostu",
                            edges: 2,
                            canSwipe: true,
                            rewardXP: reward.xp,
                            comboBonus: reward.comboBonus
                        ) {}
                        VStack(alignment: .leading, spacing: 6) {
                            Text("Odpowiedź po polsku")
                                .font(.footnote.bold())
                                .foregroundStyle(.secondary)
                            Text("prosto z mostu")
                                .frame(maxWidth: .infinity, minHeight: 56, alignment: .leading)
                                .padding(.horizontal, 16)
                                .background(Theme.surface, in: fieldShape)
                                .overlay { fieldShape.strokeBorder(Theme.line, lineWidth: 2) }
                        }
                        Button {} label: {
                            Label("Dalej", systemImage: "arrow.right.circle.fill")
                        }
                        .buttonStyle(PrimaryButtonStyle(tint: Theme.good))
                        Label("Możesz też przesunąć fiszkę", systemImage: "arrow.left.arrow.right")
                            .font(.footnote)
                            .foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity)
                    }
                    .padding(16)
                }
                .groundBackground(mood: .study)
                .navigationTitle("Nauka")
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) {
                        Text("6 w kolejce")
                            .font(.subheadline.bold())
                            .foregroundStyle(.secondary)
                            .fixedSize()
                    }
                    .sharedBackgroundVisibility(.hidden)
                }
            }
        }
        Tab("Słówka", systemImage: "books.vertical") { Color.clear }
        Tab("Dodaj", systemImage: "plus.circle") { Color.clear }
        Tab("Zawody", systemImage: "flag.checkered") { Color.clear }
        Tab("Grupa", systemImage: "person.3") { Color.clear }
    }
    .tint(Theme.accent)
    .fontDesign(.rounded)
}

#Preview("Przyciski i tła") {
    NavigationStack {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                HeroBannerCard(
                    systemImage: "sparkles",
                    title: "Nowe przyciski i tło",
                    subtitle: "Trójwymiarowe przyciski, pigułki i nastrojowe kafelki.",
                    gradient: Theme.heroGradient,
                    edgeColor: Theme.accent
                )
                HStack(spacing: 8) {
                    Button {} label: {
                        Label("Słówko", systemImage: "book.closed.fill").font(.caption.bold())
                    }
                    .buttonStyle(TactilePillButtonStyle(isSelected: true, tint: Theme.accent, fullWidth: true))

                    Button {} label: {
                        Label("Idiom", systemImage: "quote.bubble.fill").font(.caption.bold())
                    }
                    .buttonStyle(TactilePillButtonStyle(isSelected: false, tint: Theme.idiom, fullWidth: true))

                    Button {} label: {
                        Label("Gramatyka", systemImage: "text.badge.checkmark").font(.caption.bold())
                    }
                    .buttonStyle(TactilePillButtonStyle(isSelected: false, tint: Theme.grammar, fullWidth: true))
                }
                Button {} label: {
                    Label("Sprawdź", systemImage: "checkmark.circle.fill")
                }
                .buttonStyle(PrimaryButtonStyle())

                Button {} label: {
                    Label("Pokaż odpowiedź", systemImage: "lightbulb.fill")
                }
                .buttonStyle(SecondaryButtonStyle(tint: Theme.idiom))

                Button {} label: {
                    Label("Rozpocznij zawody", systemImage: "flag.checkered")
                }
                .buttonStyle(PrimaryButtonStyle(tint: Theme.flame))

                Button {} label: {
                    Label("Dalej", systemImage: "arrow.right.circle.fill")
                }
                .buttonStyle(PrimaryButtonStyle(tint: Theme.good))
            }
            .padding(16)
        }
        .groundBackground(mood: .races)
        .navigationTitle("Styl")
    }
    .tint(Theme.accent)
    .fontDesign(.rounded)
}
#endif
