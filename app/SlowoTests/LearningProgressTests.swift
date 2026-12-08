import Foundation
import Testing

@testable import Slowo

private func utcCalendar() -> Calendar {
    var calendar = Calendar(identifier: .gregorian)
    calendar.timeZone = TimeZone(secondsFromGMT: 0) ?? .current
    return calendar
}

private func utcDate(_ year: Int, _ month: Int, _ day: Int, hour: Int = 12) -> Date {
    utcCalendar().date(from: DateComponents(year: year, month: month, day: day, hour: hour))!
}

private func isolatedDefaults() -> (UserDefaults, String) {
    let suite = "slowo.tests.progress.\(UUID().uuidString)"
    let defaults = UserDefaults(suiteName: suite)!
    defaults.removePersistentDomain(forName: suite)
    return (defaults, suite)
}

@Test func levelLadderCoversAllRanksAndPrestigeLevels() {
    let l1 = LevelInfo.forXP(-20)
    #expect(l1.level == 1)
    #expect(l1.title == "Początek")
    #expect(l1.xpInLevel == 0)
    #expect(l1.xpForNext == 100)

    let l2 = LevelInfo.forXP(100)
    #expect(l2.level == 2)
    #expect(l2.title == "Wędrowiec")
    #expect(l2.xpInLevel == 0)
    #expect(l2.xpForNext == 150)

    let l3 = LevelInfo.forXP(300)
    #expect(l3.level == 3)
    #expect(l3.title == "Odkrywca")
    #expect(l3.xpInLevel == 50)
    #expect(l3.xpForNext == 250)

    let l7 = LevelInfo.forXP(2100)
    #expect(l7.level == 7)
    #expect(l7.title == "Poliglota")
    #expect(l7.xpInLevel == 0)
    #expect(l7.xpForNext == 750)

    let l9 = LevelInfo.forXP(2100 + 1500 + 200)
    #expect(l9.level == 9)
    #expect(l9.title == "Poliglota")
    #expect(l9.xpInLevel == 200)
    #expect(l9.xpForNext == 750)
}

@MainActor
@Test func reviewAwardsXPComboBonusAndResetsComboOnMiss() {
    let (defaults, suite) = isolatedDefaults()
    defer { defaults.removePersistentDomain(forName: suite) }

    let progress = LearningProgress(defaults: defaults, calendar: utcCalendar()) { utcDate(2026, 11, 20) }
    progress.bind(userId: "u1")

    let r1 = progress.recordReview(grade: .correct)
    #expect(r1.xp == 10)
    #expect(r1.combo == 1)
    #expect(r1.comboBonus == false)

    let r2 = progress.recordReview(grade: .correct)
    #expect(r2.xp == 10)
    #expect(r2.combo == 2)
    #expect(r2.comboBonus == false)

    let r3 = progress.recordReview(grade: .correct)
    #expect(r3.xp == 15)
    #expect(r3.combo == 3)
    #expect(r3.comboBonus)

    let r4 = progress.recordReview(grade: .almost)
    #expect(r4.xp == 5)
    #expect(r4.combo == 0)
    #expect(r4.comboBonus == false)

    let r5 = progress.recordReview(grade: .again)
    #expect(r5.xp == 2)
    #expect(r5.combo == 0)

    #expect(progress.totalXP == 42)
    #expect(progress.todayCount == 5)
    #expect(progress.todayCorrect == 3)
    #expect(progress.bestCombo == 3)
    #expect(progress.accuracyPercent == 60)
}

@MainActor
@Test func dailyGoalAndLevelUpTriggerOnce() {
    let (defaults, suite) = isolatedDefaults()
    defer { defaults.removePersistentDomain(forName: suite) }

    let progress = LearningProgress(defaults: defaults, calendar: utcCalendar()) { utcDate(2026, 11, 20) }
    progress.bind(userId: "u1")
    progress.dailyGoal = 5

    var goalHits = 0
    var levelUps = 0
    for _ in 0..<8 {
        let reward = progress.recordReview(grade: .correct)
        if reward.didCompleteGoal { goalHits += 1 }
        if reward.didLevelUp { levelUps += 1 }
    }

    // 10 + 10 + 15*6 = 110 XP -> crosses 100 XP threshold into level 2 once.
    #expect(goalHits == 1)
    #expect(levelUps == 1)
    #expect(progress.isGoalMet)
    #expect(progress.levelInfo.level == 2)

    progress.dailyGoal = 2
    #expect(progress.dailyGoal == 5)
    progress.dailyGoal = 500
    #expect(progress.dailyGoal == 100)
}

@MainActor
@Test func streakContinuesAcrossDaysAndResetsAfterMissedDay() {
    let (defaults, suite) = isolatedDefaults()
    defer { defaults.removePersistentDomain(forName: suite) }

    var currentDate = utcDate(2026, 11, 20)
    let progress = LearningProgress(defaults: defaults, calendar: utcCalendar()) { currentDate }
    progress.bind(userId: "u1")

    #expect(progress.streakDays == 0)
    #expect(progress.isActiveToday == false)

    progress.recordReview(grade: .correct)
    #expect(progress.streakDays == 1)
    #expect(progress.isActiveToday)

    // Same day does not double-increment streak.
    progress.recordReview(grade: .correct)
    #expect(progress.streakDays == 1)

    // Next day: streak is still alive before first review, then increments to 2.
    currentDate = utcDate(2026, 11, 21)
    progress.refreshDay()
    #expect(progress.todayCount == 0)
    #expect(progress.streakDays == 1)
    #expect(progress.isActiveToday == false)

    progress.recordReview(grade: .almost)
    #expect(progress.streakDays == 2)
    #expect(progress.isActiveToday)

    // Skip Nov 22 -> on Nov 23 streak expires to 0 and restarts at 1 on next review.
    currentDate = utcDate(2026, 11, 23)
    #expect(progress.streakDays == 0)
    progress.recordReview(grade: .correct)
    #expect(progress.streakDays == 1)
}

@MainActor
@Test func raceWinBonusIsDeduplicatedAndPersistedPerUser() {
    let (defaults, suite) = isolatedDefaults()
    defer { defaults.removePersistentDomain(forName: suite) }

    let date = utcDate(2026, 11, 20)
    let first = LearningProgress(defaults: defaults, calendar: utcCalendar()) { date }
    first.bind(userId: "u1")
    first.recordReview(grade: .correct)

    #expect(first.recordRaceWin(raceId: "r1") == LearningProgress.raceWinBonusXP)
    #expect(first.recordRaceWin(raceId: "r1") == 0)
    #expect(first.totalXP == 10 + LearningProgress.raceWinBonusXP)

    // Re-binding a fresh instance restores u1's stats and keeps u2 isolated.
    let second = LearningProgress(defaults: defaults, calendar: utcCalendar()) { date }
    second.bind(userId: "u1")
    #expect(second.totalXP == 10 + LearningProgress.raceWinBonusXP)
    #expect(second.todayCount == 1)
    #expect(second.accuracyPercent == 100)
    #expect(second.recordRaceWin(raceId: "r1") == 0)

    second.bind(userId: "u2")
    #expect(second.totalXP == 0)
    #expect(second.todayCount == 0)
    #expect(second.accuracyPercent == nil)

    second.bind(userId: nil)
    #expect(second.totalXP == 0)
}

@MainActor
@Test func achievementBadgesUnlockAcrossMilestones() {
    let (defaults, suite) = isolatedDefaults()
    defer { defaults.removePersistentDomain(forName: suite) }

    var currentDate = utcDate(2026, 11, 20)
    let progress = LearningProgress(defaults: defaults, calendar: utcCalendar()) { currentDate }
    progress.bind(userId: "u1")
    progress.dailyGoal = 5

    #expect(progress.unlockedBadgeCount == 0)

    // Day 1: 5 correct reviews -> unlocks first_review, daily_goal, combo_5 (XP = 65).
    for _ in 0..<5 {
        progress.recordReview(grade: .correct)
    }
    let day1Unlocked = Set(progress.badges.filter(\.unlocked).map(\.id))
    #expect(day1Unlocked == ["first_review", "daily_goal", "combo_5"])

    // Day 2 & Day 3 reviews -> unlocks streak_3 and crosses 100 XP with a race win.
    currentDate = utcDate(2026, 11, 21)
    progress.recordReview(grade: .correct)
    currentDate = utcDate(2026, 11, 22)
    progress.recordReview(grade: .correct)
    progress.recordRaceWin(raceId: "race-1")

    #expect(progress.bestStreak == 3)
    #expect(progress.unlockedBadgeCount == progress.badges.count)
}

@MainActor
@Test func legacySnapshotDecodesWithoutDataLoss() throws {
    let (defaults, suite) = isolatedDefaults()
    defer { defaults.removePersistentDomain(forName: suite) }

    // Legacy v0.46.0 payload before badge counters were added.
    let legacyJSON = """
    {
        "totalXP": 140,
        "dailyGoal": 10,
        "storedStreak": 4,
        "lastActiveDay": "2026-11-20",
        "todayDay": "2026-11-20",
        "todayCount": 3,
        "todayCorrect": 3,
        "todayXP": 35,
        "rewardedRaceIDs": ["race-old"]
    }
    """
    defaults.set(Data(legacyJSON.utf8), forKey: "slowo.progress.legacy")

    let progress = LearningProgress(defaults: defaults, calendar: utcCalendar()) { utcDate(2026, 11, 20) }
    progress.bind(userId: "legacy")

    #expect(progress.totalXP == 140)
    #expect(progress.streakDays == 4)
    #expect(progress.bestStreak == 4)
    #expect(progress.totalReviews == 3)
    #expect(progress.raceWinsCount == 1)

    let unlocked = Set(progress.badges.filter(\.unlocked).map(\.id))
    #expect(unlocked.contains("first_review"))
    #expect(unlocked.contains("streak_3"))
    #expect(unlocked.contains("race_win"))
    #expect(unlocked.contains("xp_100"))
}
