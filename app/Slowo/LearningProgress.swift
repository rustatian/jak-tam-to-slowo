import Foundation
import Observation

/// Result of one graded card review, used to animate XP, combo, daily goal, and level-up feedback.
struct ReviewReward: Equatable, Sendable {
    let xp: Int
    let combo: Int
    let comboBonus: Bool
    let didCompleteGoal: Bool
    let didLevelUp: Bool
    let level: Int
    let rankTitle: String
}

/// Unlockable learning milestone displayed in the progress summary and end-of-session celebration.
struct AchievementBadge: Identifiable, Equatable, Sendable {
    let id: String
    let title: String
    let subtitle: String
    let systemImage: String
    let unlocked: Bool
}

/// Level ladder computed deterministically from total XP.
struct LevelInfo: Equatable, Sendable {
    let level: Int
    let title: String
    let xpInLevel: Int
    let xpForNext: Int

    var progress: Double {
        guard xpForNext > 0 else { return 1 }
        return min(1, max(0, Double(xpInLevel) / Double(xpForNext)))
    }

    private static let thresholds: [(xp: Int, title: String)] = [
        (0, "Początek"),
        (100, "Wędrowiec"),
        (250, "Odkrywca"),
        (500, "Znawca"),
        (900, "Gawędziarz"),
        (1400, "Mistrz słów"),
        (2100, "Poliglota"),
    ]
    private static let prestigeStep = 750

    static func forXP(_ totalXP: Int) -> LevelInfo {
        let xp = max(0, totalXP)
        for index in 0..<(thresholds.count - 1) {
            let current = thresholds[index]
            let next = thresholds[index + 1]
            if xp < next.xp {
                return LevelInfo(
                    level: index + 1,
                    title: current.title,
                    xpInLevel: xp - current.xp,
                    xpForNext: next.xp - current.xp
                )
            }
        }
        let base = thresholds[thresholds.count - 1]
        let extra = xp - base.xp
        let extraLevels = extra / prestigeStep
        return LevelInfo(
            level: thresholds.count + extraLevels,
            title: base.title,
            xpInLevel: extra % prestigeStep,
            xpForNext: prestigeStep
        )
    }
}

/// Tracks per-learner XP, levels, daily goal progress, daily streak, achievement badges, and session combo.
@MainActor
@Observable
final class LearningProgress {
    nonisolated static let goalPresets = [5, 10, 20, 30]
    nonisolated static let defaultDailyGoal = 10
    nonisolated static let raceWinBonusXP = 30

    private struct Snapshot: Codable, Equatable {
        var totalXP: Int = 0
        var dailyGoal: Int = LearningProgress.defaultDailyGoal
        var storedStreak: Int = 0
        var bestStreak: Int = 0
        var lastActiveDay: String?
        var todayDay: String?
        var todayCount: Int = 0
        var todayCorrect: Int = 0
        var totalReviews: Int = 0
        var goalsMetCount: Int = 0
        var allTimeBestCombo: Int = 0
        var rewardedRaceIDs: [String] = []

        init() {}

        init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: CodingKeys.self)
            totalXP = try c.decodeIfPresent(Int.self, forKey: .totalXP) ?? 0
            dailyGoal = try c.decodeIfPresent(Int.self, forKey: .dailyGoal) ?? LearningProgress.defaultDailyGoal
            storedStreak = try c.decodeIfPresent(Int.self, forKey: .storedStreak) ?? 0
            lastActiveDay = try c.decodeIfPresent(String.self, forKey: .lastActiveDay)
            todayDay = try c.decodeIfPresent(String.self, forKey: .todayDay)
            todayCount = try c.decodeIfPresent(Int.self, forKey: .todayCount) ?? 0
            todayCorrect = try c.decodeIfPresent(Int.self, forKey: .todayCorrect) ?? 0
            let decodedBestStreak = try c.decodeIfPresent(Int.self, forKey: .bestStreak) ?? 0
            bestStreak = max(storedStreak, decodedBestStreak)
            let decodedReviews = try c.decodeIfPresent(Int.self, forKey: .totalReviews) ?? 0
            totalReviews = max(todayCount, decodedReviews)
            goalsMetCount = try c.decodeIfPresent(Int.self, forKey: .goalsMetCount) ?? (todayCount >= dailyGoal ? 1 : 0)
            allTimeBestCombo = try c.decodeIfPresent(Int.self, forKey: .allTimeBestCombo) ?? 0
            rewardedRaceIDs = try c.decodeIfPresent([String].self, forKey: .rewardedRaceIDs) ?? []
        }
    }

    private let defaults: UserDefaults
    private let calendar: Calendar
    private let now: () -> Date
    private var userId: String?
    @ObservationIgnored private var snapshot = Snapshot()

    private(set) var totalXP = 0
    private var dailyGoalValue = LearningProgress.defaultDailyGoal
    private var storedStreak = 0
    private var bestStreakValue = 0
    private var lastActiveDay: String?
    private var todayDay: String?
    private var todayCountValue = 0
    private var todayCorrectValue = 0
    private(set) var totalReviews = 0
    private var goalsMetCount = 0
    private var allTimeBestComboValue = 0
    private(set) var raceWinsCount = 0

    private(set) var sessionCount = 0
    private(set) var sessionCorrect = 0
    private(set) var sessionXP = 0
    private(set) var currentCombo = 0
    private(set) var bestCombo = 0

    init(
        defaults: UserDefaults = .standard,
        calendar: Calendar = .current,
        now: @escaping () -> Date = Date.init
    ) {
        self.defaults = defaults
        self.calendar = calendar
        self.now = now
    }

    /// Loads persisted progress for the signed-in learner and resets in-memory session counters.
    func bind(userId: String?) {
        guard self.userId != userId else {
            refreshDay()
            return
        }
        self.userId = userId
        resetSession()
        guard let userId else {
            snapshot = Snapshot()
            syncObservedFields()
            return
        }
        if let data = defaults.data(forKey: storageKey(for: userId)),
           let decoded = try? JSONDecoder().decode(Snapshot.self, from: data) {
            snapshot = decoded
        } else {
            snapshot = Snapshot()
        }
        refreshDay()
        syncObservedFields()
    }

    /// Updates date-sensitive counters when a new calendar day starts.
    func refreshDay() {
        if rolloverDayIfNeeded(today: dayKey(for: now())) {
            syncObservedFields()
            save()
        }
    }

    func resetSession() {
        sessionCount = 0
        sessionCorrect = 0
        sessionXP = 0
        currentCombo = 0
        bestCombo = 0
    }

    var bestStreak: Int { max(bestStreakValue, streakDays) }

    var allTimeBestCombo: Int { max(allTimeBestComboValue, bestCombo) }

    var levelInfo: LevelInfo { LevelInfo.forXP(totalXP) }

    var dailyGoal: Int {
        get { dailyGoalValue }
        set {
            let clamped = min(100, max(5, newValue))
            guard snapshot.dailyGoal != clamped else { return }
            snapshot.dailyGoal = clamped
            syncObservedFields()
            save()
        }
    }

    var todayCount: Int {
        todayDay == dayKey(for: now()) ? todayCountValue : 0
    }

    var todayCorrect: Int {
        todayDay == dayKey(for: now()) ? todayCorrectValue : 0
    }

    var goalProgress: Double {
        guard dailyGoal > 0 else { return 0 }
        return min(1, Double(todayCount) / Double(dailyGoal))
    }

    var isGoalMet: Bool { todayCount >= dailyGoal }

    var isActiveToday: Bool { lastActiveDay == dayKey(for: now()) }

    /// Active streak in days. Stays alive through today if the learner practiced yesterday, otherwise resets to 0.
    var streakDays: Int {
        guard let last = lastActiveDay, storedStreak > 0 else { return 0 }
        let today = dayKey(for: now())
        if last == today || last == yesterdayKey() {
            return storedStreak
        }
        return 0
    }

    /// Accuracy percentage (0...100) for the current session, or today when no session review happened yet.
    var accuracyPercent: Int? {
        if sessionCount > 0 {
            return Int((Double(sessionCorrect) / Double(sessionCount) * 100).rounded())
        }
        if todayCount > 0 {
            return Int((Double(todayCorrect) / Double(todayCount) * 100).rounded())
        }
        return nil
    }

    /// Six deterministic achievement badges unlocked through reviews, streaks, combos, XP, and races.
    var badges: [AchievementBadge] {
        [
            AchievementBadge(
                id: "first_review",
                title: "Pierwszy krok",
                subtitle: "Pierwsza powtórka",
                systemImage: "sparkles",
                unlocked: totalReviews >= 1
            ),
            AchievementBadge(
                id: "daily_goal",
                title: "Cel dnia",
                subtitle: "Ukończony cel dzienny",
                systemImage: "checkmark.seal.fill",
                unlocked: goalsMetCount >= 1 || isGoalMet
            ),
            AchievementBadge(
                id: "streak_3",
                title: "W ogniu",
                subtitle: "Seria 3 dni",
                systemImage: "flame.fill",
                unlocked: bestStreak >= 3
            ),
            AchievementBadge(
                id: "combo_5",
                title: "Seria 5×",
                subtitle: "5 poprawnych z rzędu",
                systemImage: "bolt.fill",
                unlocked: allTimeBestCombo >= 5
            ),
            AchievementBadge(
                id: "race_win",
                title: "Mistrz zawodów",
                subtitle: "Wygrane zawody",
                systemImage: "trophy.fill",
                unlocked: raceWinsCount >= 1
            ),
            AchievementBadge(
                id: "xp_100",
                title: "Setka XP",
                subtitle: "100 zdobytych XP",
                systemImage: "star.fill",
                unlocked: totalXP >= 100
            ),
        ]
    }

    var unlockedBadgeCount: Int {
        badges.count(where: \.unlocked)
    }

    /// Records one graded card answer and returns the earned XP and milestone flags.
    @discardableResult
    func recordReview(grade: Components.Schemas.Grade) -> ReviewReward {
        let today = dayKey(for: now())
        _ = rolloverDayIfNeeded(today: today)

        let oldLevel = levelInfo.level
        let oldTodayCount = snapshot.todayCount

        if snapshot.lastActiveDay != today {
            if snapshot.lastActiveDay == yesterdayKey(), snapshot.storedStreak > 0 {
                snapshot.storedStreak += 1
            } else {
                snapshot.storedStreak = 1
            }
            snapshot.lastActiveDay = today
        } else if snapshot.storedStreak == 0 {
            snapshot.storedStreak = 1
        }
        snapshot.bestStreak = max(snapshot.bestStreak, snapshot.storedStreak)

        let earnedXP: Int
        let comboBonus: Bool
        switch grade {
        case .correct:
            currentCombo += 1
            bestCombo = max(bestCombo, currentCombo)
            snapshot.allTimeBestCombo = max(snapshot.allTimeBestCombo, currentCombo)
            comboBonus = currentCombo >= 3
            earnedXP = comboBonus ? 15 : 10
            snapshot.todayCorrect += 1
            sessionCorrect += 1
        case .almost:
            currentCombo = 0
            comboBonus = false
            earnedXP = 5
        case .again:
            currentCombo = 0
            comboBonus = false
            earnedXP = 2
        }

        snapshot.totalXP += earnedXP
        snapshot.todayCount += 1
        snapshot.totalReviews += 1
        sessionCount += 1
        sessionXP += earnedXP

        let didCompleteGoal = oldTodayCount < dailyGoal && snapshot.todayCount >= dailyGoal
        if didCompleteGoal {
            snapshot.goalsMetCount += 1
        }

        syncObservedFields()
        let newLevelInfo = levelInfo
        let reward = ReviewReward(
            xp: earnedXP,
            combo: currentCombo,
            comboBonus: comboBonus,
            didCompleteGoal: didCompleteGoal,
            didLevelUp: newLevelInfo.level > oldLevel,
            level: newLevelInfo.level,
            rankTitle: newLevelInfo.title
        )
        save()
        return reward
    }

    /// Awards a one-time XP bonus when the signed-in learner wins a race.
    @discardableResult
    func recordRaceWin(raceId: String) -> Int {
        guard !snapshot.rewardedRaceIDs.contains(raceId) else { return 0 }
        _ = rolloverDayIfNeeded(today: dayKey(for: now()))
        snapshot.totalXP += Self.raceWinBonusXP
        sessionXP += Self.raceWinBonusXP
        snapshot.rewardedRaceIDs.append(raceId)
        syncObservedFields()
        save()
        return Self.raceWinBonusXP
    }

    private func syncObservedFields() {
        if totalXP != snapshot.totalXP { totalXP = snapshot.totalXP }
        if dailyGoalValue != snapshot.dailyGoal { dailyGoalValue = snapshot.dailyGoal }
        if storedStreak != snapshot.storedStreak { storedStreak = snapshot.storedStreak }
        if bestStreakValue != snapshot.bestStreak { bestStreakValue = snapshot.bestStreak }
        if lastActiveDay != snapshot.lastActiveDay { lastActiveDay = snapshot.lastActiveDay }
        if todayDay != snapshot.todayDay { todayDay = snapshot.todayDay }
        if todayCountValue != snapshot.todayCount { todayCountValue = snapshot.todayCount }
        if todayCorrectValue != snapshot.todayCorrect { todayCorrectValue = snapshot.todayCorrect }
        if totalReviews != snapshot.totalReviews { totalReviews = snapshot.totalReviews }
        if goalsMetCount != snapshot.goalsMetCount { goalsMetCount = snapshot.goalsMetCount }
        if allTimeBestComboValue != snapshot.allTimeBestCombo { allTimeBestComboValue = snapshot.allTimeBestCombo }
        let wins = snapshot.rewardedRaceIDs.count
        if raceWinsCount != wins { raceWinsCount = wins }
    }

    @discardableResult
    private func rolloverDayIfNeeded(today: String) -> Bool {
        guard snapshot.todayDay != today else { return false }
        snapshot.todayDay = today
        snapshot.todayCount = 0
        snapshot.todayCorrect = 0
        return true
    }

    private func storageKey(for userId: String) -> String {
        "slowo.progress.\(userId)"
    }

    private func dayKey(for date: Date) -> String {
        let c = calendar.dateComponents([.year, .month, .day], from: date)
        return "\(padded(c.year ?? 0, width: 4))-\(padded(c.month ?? 0, width: 2))-\(padded(c.day ?? 0, width: 2))"
    }

    private func padded(_ value: Int, width: Int) -> String {
        let raw = String(max(0, value))
        guard raw.count < width else { return raw }
        return String(repeating: "0", count: width - raw.count) + raw
    }

    private func yesterdayKey() -> String {
        let current = now()
        let yesterday = calendar.date(byAdding: .day, value: -1, to: current) ?? current
        return dayKey(for: yesterday)
    }

    private func save() {
        guard let userId, let data = try? JSONEncoder().encode(snapshot) else { return }
        defaults.set(data, forKey: storageKey(for: userId))
    }
}
