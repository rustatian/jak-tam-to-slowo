import Foundation
import OpenAPIRuntime
import Synchronization
import Testing

@testable import Slowo

/// Answers each API call from a queue and keeps the calls in order.
final class FakeAPI: APIProtocol {
    struct Answers: Sendable {
        var getMe: [Operations.GetMe.Output] = []
        var updateMe: [Operations.UpdateMe.Output] = []
        var deleteMe: [Operations.DeleteMe.Output] = []
        var giveAiConsent: [Operations.GiveAiConsent.Output] = []
        var withdrawAiConsent: [Operations.WithdrawAiConsent.Output] = []
        var registerDevice: [Operations.RegisterDevice.Output] = []
        var deleteDevice: [Operations.DeleteDevice.Output] = []
        var createGroup: [Operations.CreateGroup.Output] = []
        var getGroup: [Operations.GetGroup.Output] = []
        var updateGroup: [Operations.UpdateGroup.Output] = []
        var listGroupMembers: [Operations.ListGroupMembers.Output] = []
        var removeGroupMember: [Operations.RemoveGroupMember.Output] = []
        var createCard: [Operations.CreateCard.Output] = []
        var listCards: [Operations.ListCards.Output] = []
        var listCardsByQuery: [String: [Operations.ListCards.Output]] = [:]
        var updateCard: [Operations.UpdateCard.Output] = []
        var archiveCard: [Operations.ArchiveCard.Output] = []
        var getStudyQueue: [Operations.GetStudyQueue.Output] = []
        var createReview: [Operations.CreateReview.Output] = []
        var createDraft: [Operations.CreateDraft.Output] = []
        var createGrammarCheck: [Operations.CreateGrammarCheck.Output] = []
        var startRace: [Operations.StartRace.Output] = []
        var listRaces: [Operations.ListRaces.Output] = []
        var getCurrentRace: [Operations.GetCurrentRace.Output] = []
        var cancelRace: [Operations.CancelRace.Output] = []
        var joinRace: [Operations.JoinRace.Output] = []
        var getRaceStudyQueue: [Operations.GetRaceStudyQueue.Output] = []
    }

    struct Empty: Error {}

    private let state: Mutex<(answers: Answers, calls: [String], updates: [Components.Schemas.MeUpdate], inputs: [String], reviews: [Components.Schemas.ReviewCreate], created: [Components.Schemas.CardCreate])>
    private let holdGetMe: (@Sendable (_ call: Int) async -> Void)?
    private let holdUpdateMe: (@Sendable (_ call: Int) async -> Void)?
    private let holdRegisterDevice: (@Sendable (_ call: Int) async -> Void)?
    private let holdGetGroup: (@Sendable (_ call: Int) async -> Void)?
    private let holdListGroupMembers: (@Sendable (_ call: Int) async -> Void)?
    /// Runs in `listCards` after the answer is taken, with the number of the `listCards` call, from 1.
    private let holdListCards: (@Sendable (_ call: Int) async -> Void)?
    private let holdGetStudyQueue: (@Sendable (_ call: Int) async -> Void)?
    private let holdCreateReview: (@Sendable (_ call: Int) async -> Void)?
    private let holdCreateDraft: (@Sendable (_ call: Int) async -> Void)?
    private let holdCreateGrammarCheck: (@Sendable (_ call: Int) async -> Void)?
    private let holdGetCurrentRace: (@Sendable (_ call: Int) async -> Void)?
    private let holdListRaces: (@Sendable (_ call: Int) async -> Void)?
    private let holdGetRaceStudyQueue: (@Sendable (_ call: Int) async -> Void)?
    private let holdCreateCard: (@Sendable (_ call: Int) async -> Void)?

    init(
        _ answers: Answers,
        holdGetMe: (@Sendable (_ call: Int) async -> Void)? = nil,
        holdUpdateMe: (@Sendable (_ call: Int) async -> Void)? = nil,
        holdRegisterDevice: (@Sendable (_ call: Int) async -> Void)? = nil,
        holdGetGroup: (@Sendable (_ call: Int) async -> Void)? = nil,
        holdListGroupMembers: (@Sendable (_ call: Int) async -> Void)? = nil,
        holdListCards: (@Sendable (_ call: Int) async -> Void)? = nil,
        holdGetStudyQueue: (@Sendable (_ call: Int) async -> Void)? = nil,
        holdCreateReview: (@Sendable (_ call: Int) async -> Void)? = nil,
        holdCreateDraft: (@Sendable (_ call: Int) async -> Void)? = nil,
        holdCreateGrammarCheck: (@Sendable (_ call: Int) async -> Void)? = nil,
        holdGetCurrentRace: (@Sendable (_ call: Int) async -> Void)? = nil,
        holdListRaces: (@Sendable (_ call: Int) async -> Void)? = nil,
        holdGetRaceStudyQueue: (@Sendable (_ call: Int) async -> Void)? = nil,
        holdCreateCard: (@Sendable (_ call: Int) async -> Void)? = nil
    ) {
        state = Mutex((answers, [], [], [], [], []))
        self.holdGetMe = holdGetMe
        self.holdUpdateMe = holdUpdateMe
        self.holdRegisterDevice = holdRegisterDevice
        self.holdGetGroup = holdGetGroup
        self.holdListGroupMembers = holdListGroupMembers
        self.holdListCards = holdListCards
        self.holdGetStudyQueue = holdGetStudyQueue
        self.holdCreateReview = holdCreateReview
        self.holdCreateDraft = holdCreateDraft
        self.holdCreateGrammarCheck = holdCreateGrammarCheck
        self.holdGetCurrentRace = holdGetCurrentRace
        self.holdListRaces = holdListRaces
        self.holdGetRaceStudyQueue = holdGetRaceStudyQueue
        self.holdCreateCard = holdCreateCard
    }

    var calls: [String] { state.withLock { $0.calls } }
    var updates: [Components.Schemas.MeUpdate] { state.withLock { $0.updates } }
    var inputs: [String] { state.withLock { $0.inputs } }
    var reviews: [Components.Schemas.ReviewCreate] { state.withLock { $0.reviews } }
    var created: [Components.Schemas.CardCreate] { state.withLock { $0.created } }

    private static func next<T>(_ queue: inout [T]) throws -> T {
        guard !queue.isEmpty else { throw Empty() }
        return queue.removeFirst()
    }

    func getMe(_ input: Operations.GetMe.Input) async throws -> Operations.GetMe.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("getMe")
            return (s.calls.count { $0 == "getMe" }, try Self.next(&s.answers.getMe))
        }
        await holdGetMe?(call)
        return answer
    }

    func updateMe(_ input: Operations.UpdateMe.Input) async throws -> Operations.UpdateMe.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("updateMe")
            if case let .json(change) = input.body {
                s.updates.append(change)
            }
            return (s.calls.count { $0 == "updateMe" }, try Self.next(&s.answers.updateMe))
        }
        await holdUpdateMe?(call)
        return answer
    }

    func deleteMe(_ input: Operations.DeleteMe.Input) async throws -> Operations.DeleteMe.Output {
        try state.withLock { s in
            s.calls.append("deleteMe")
            return try Self.next(&s.answers.deleteMe)
        }
    }

    func giveAiConsent(_ input: Operations.GiveAiConsent.Input) async throws -> Operations.GiveAiConsent.Output {
        try state.withLock { s in
            s.calls.append("giveAiConsent")
            return try Self.next(&s.answers.giveAiConsent)
        }
    }

    func withdrawAiConsent(_ input: Operations.WithdrawAiConsent.Input) async throws -> Operations.WithdrawAiConsent.Output {
        try state.withLock { s in
            s.calls.append("withdrawAiConsent")
            return try Self.next(&s.answers.withdrawAiConsent)
        }
    }

    func registerDevice(_ input: Operations.RegisterDevice.Input) async throws -> Operations.RegisterDevice.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("registerDevice")
            let env: String
            if case let .json(body) = input.body, let value = body.environment {
                env = value.rawValue
            } else {
                env = "-"
            }
            s.inputs.append("registerDevice \(input.path.token) \(env)")
            return (s.calls.count { $0 == "registerDevice" }, try Self.next(&s.answers.registerDevice))
        }
        await holdRegisterDevice?(call)
        return answer
    }

    func deleteDevice(_ input: Operations.DeleteDevice.Input) async throws -> Operations.DeleteDevice.Output {
        try state.withLock { s in
            s.calls.append("deleteDevice")
            s.inputs.append("deleteDevice \(input.path.token)")
            return try Self.next(&s.answers.deleteDevice)
        }
    }

    func createGroup(_ input: Operations.CreateGroup.Input) async throws -> Operations.CreateGroup.Output {
        try state.withLock { s in
            s.calls.append("createGroup")
            if case let .json(group) = input.body {
                s.inputs.append("createGroup \(group.name)")
            }
            return try Self.next(&s.answers.createGroup)
        }
    }

    func getGroup(_ input: Operations.GetGroup.Input) async throws -> Operations.GetGroup.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("getGroup")
            return (s.calls.count { $0 == "getGroup" }, try Self.next(&s.answers.getGroup))
        }
        await holdGetGroup?(call)
        return answer
    }

    func updateGroup(_ input: Operations.UpdateGroup.Input) async throws -> Operations.UpdateGroup.Output {
        try state.withLock { s in
            s.calls.append("updateGroup")
            if case let .json(change) = input.body {
                s.inputs.append("updateGroup \(input.path.groupId) \(change.name ?? "")")
            }
            return try Self.next(&s.answers.updateGroup)
        }
    }

    func listGroupMembers(_ input: Operations.ListGroupMembers.Input) async throws -> Operations.ListGroupMembers.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("listGroupMembers")
            return (s.calls.count { $0 == "listGroupMembers" }, try Self.next(&s.answers.listGroupMembers))
        }
        await holdListGroupMembers?(call)
        return answer
    }

    func removeGroupMember(_ input: Operations.RemoveGroupMember.Input) async throws -> Operations.RemoveGroupMember.Output {
        try state.withLock { s in
            s.calls.append("removeGroupMember")
            s.inputs.append("removeGroupMember \(input.path.groupId) \(input.path.userId)")
            return try Self.next(&s.answers.removeGroupMember)
        }
    }

    func createCard(_ input: Operations.CreateCard.Input) async throws -> Operations.CreateCard.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("createCard")
            if case let .json(card) = input.body {
                s.inputs.append("createCard \(input.path.groupId) \(card.pl)")
                s.created.append(card)
            }
            return (s.calls.count { $0 == "createCard" }, try Self.next(&s.answers.createCard))
        }
        await holdCreateCard?(call)
        return answer
    }

    func listCards(_ input: Operations.ListCards.Input) async throws -> Operations.ListCards.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("listCards")
            var record = "listCards \(input.path.groupId) \(input.query.q ?? "-")"
            if let kinds = input.query.kind {
                record += " kind=\(kinds.map(\.rawValue).joined(separator: ","))"
            }
            if let limit = input.query.limit {
                record += " limit=\(limit)"
            }
            if let after = input.query.after {
                record += " after=\(after)"
            }
            s.inputs.append(record)
            let call = s.calls.count { $0 == "listCards" }
            if let q = input.query.q, var queue = s.answers.listCardsByQuery[q], !queue.isEmpty {
                let answer = queue.removeFirst()
                s.answers.listCardsByQuery[q] = queue
                return (call, answer)
            }
            return (call, try Self.next(&s.answers.listCards))
        }
        await holdListCards?(call)
        return answer
    }

    func updateCard(_ input: Operations.UpdateCard.Input) async throws -> Operations.UpdateCard.Output {
        try state.withLock { s in
            s.calls.append("updateCard")
            if case let .json(change) = input.body {
                s.inputs.append("updateCard \(input.path.groupId) \(input.path.cardId) \(change.pl ?? "-")")
            }
            return try Self.next(&s.answers.updateCard)
        }
    }

    func archiveCard(_ input: Operations.ArchiveCard.Input) async throws -> Operations.ArchiveCard.Output {
        try state.withLock { s in
            s.calls.append("archiveCard")
            s.inputs.append("archiveCard \(input.path.groupId) \(input.path.cardId)")
            return try Self.next(&s.answers.archiveCard)
        }
    }

    func getStudyQueue(_ input: Operations.GetStudyQueue.Input) async throws -> Operations.GetStudyQueue.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("getStudyQueue")
            s.inputs.append("getStudyQueue \(input.path.groupId)")
            return (s.calls.count { $0 == "getStudyQueue" }, try Self.next(&s.answers.getStudyQueue))
        }
        await holdGetStudyQueue?(call)
        return answer
    }

    func createReview(_ input: Operations.CreateReview.Input) async throws -> Operations.CreateReview.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("createReview")
            if case let .json(review) = input.body {
                s.inputs.append("createReview \(input.path.groupId) \(review.cardId) \(review.progressVersion) \(review.direction.rawValue) \(review.answer.isEmpty ? "-" : review.answer)")
                s.reviews.append(review)
            }
            return (s.calls.count { $0 == "createReview" }, try Self.next(&s.answers.createReview))
        }
        await holdCreateReview?(call)
        return answer
    }

    func createDraft(_ input: Operations.CreateDraft.Input) async throws -> Operations.CreateDraft.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("createDraft")
            if case let .json(draft) = input.body {
                var record = "createDraft \(input.path.groupId) \(draft.text)"
                if let kind = draft.kind {
                    record += " kind=\(kind.rawValue)"
                }
                s.inputs.append(record)
            }
            return (s.calls.count { $0 == "createDraft" }, try Self.next(&s.answers.createDraft))
        }
        await holdCreateDraft?(call)
        return answer
    }

    func createGrammarCheck(_ input: Operations.CreateGrammarCheck.Input) async throws -> Operations.CreateGrammarCheck.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("createGrammarCheck")
            if case let .json(check) = input.body {
                s.inputs.append("createGrammarCheck \(input.path.groupId) \(check.text)")
            }
            return (s.calls.count { $0 == "createGrammarCheck" }, try Self.next(&s.answers.createGrammarCheck))
        }
        await holdCreateGrammarCheck?(call)
        return answer
    }

    func startRace(_ input: Operations.StartRace.Input) async throws -> Operations.StartRace.Output {
        try state.withLock { s in
            s.calls.append("startRace")
            if case let .json(race) = input.body {
                s.inputs.append("startRace \(input.path.groupId) \(race.direction.rawValue) \(race.target)")
            }
            return try Self.next(&s.answers.startRace)
        }
    }

    func listRaces(_ input: Operations.ListRaces.Input) async throws -> Operations.ListRaces.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("listRaces")
            var record = "listRaces \(input.path.groupId)"
            if let limit = input.query.limit {
                record += " limit=\(limit)"
            }
            if let after = input.query.after {
                record += " after=\(after)"
            }
            s.inputs.append(record)
            return (s.calls.count { $0 == "listRaces" }, try Self.next(&s.answers.listRaces))
        }
        await holdListRaces?(call)
        return answer
    }

    func getCurrentRace(_ input: Operations.GetCurrentRace.Input) async throws -> Operations.GetCurrentRace.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("getCurrentRace")
            s.inputs.append("getCurrentRace \(input.path.groupId)")
            return (s.calls.count { $0 == "getCurrentRace" }, try Self.next(&s.answers.getCurrentRace))
        }
        await holdGetCurrentRace?(call)
        return answer
    }

    func cancelRace(_ input: Operations.CancelRace.Input) async throws -> Operations.CancelRace.Output {
        try state.withLock { s in
            s.calls.append("cancelRace")
            s.inputs.append("cancelRace \(input.path.groupId) \(input.path.raceId)")
            return try Self.next(&s.answers.cancelRace)
        }
    }

    func joinRace(_ input: Operations.JoinRace.Input) async throws -> Operations.JoinRace.Output {
        try state.withLock { s in
            s.calls.append("joinRace")
            s.inputs.append("joinRace \(input.path.groupId) \(input.path.raceId)")
            return try Self.next(&s.answers.joinRace)
        }
    }

    func getRaceStudyQueue(_ input: Operations.GetRaceStudyQueue.Input) async throws -> Operations.GetRaceStudyQueue.Output {
        let (call, answer) = try state.withLock { s in
            s.calls.append("getRaceStudyQueue")
            s.inputs.append("getRaceStudyQueue \(input.path.groupId) \(input.path.raceId)")
            return (s.calls.count { $0 == "getRaceStudyQueue" }, try Self.next(&s.answers.getRaceStudyQueue))
        }
        await holdGetRaceStudyQueue?(call)
        return answer
    }
}

/// Suspends the first caller until a second caller arrives, proving both operations overlap concurrently.
final class ConcurrencyBarrier: Sendable {
    private enum State {
        case idle
        case waiting(CheckedContinuation<Void, Never>)
        case released
    }

    private let state = Mutex(State.idle)

    func arrive() async {
        await withTaskCancellationHandler {
            await withCheckedContinuation { (continuation: CheckedContinuation<Void, Never>) in
                let toResume: [CheckedContinuation<Void, Never>] = state.withLock { s in
                    if Task.isCancelled {
                        switch s {
                        case .idle, .released:
                            s = .released
                            return [continuation]
                        case let .waiting(first):
                            s = .released
                            return [first, continuation]
                        }
                    }
                    switch s {
                    case .idle:
                        s = .waiting(continuation)
                        return []
                    case let .waiting(first):
                        s = .released
                        return [first, continuation]
                    case .released:
                        return [continuation]
                    }
                }
                for item in toResume {
                    item.resume()
                }
            }
        } onCancel: {
            let waiting: CheckedContinuation<Void, Never>? = state.withLock { s in
                switch s {
                case let .waiting(first):
                    s = .released
                    return first
                case .idle, .released:
                    return nil
                }
            }
            waiting?.resume()
        }
    }
}

let oldMe = Components.Schemas.Me(id: "s1", email: "ola@example.com", displayName: "", direction: .ruPl, reminder: false)
let namedMe = Components.Schemas.Me(id: "s1", email: "ola@example.com", displayName: "Ola", direction: .ruPl, reminder: false)
let consentMe = Components.Schemas.Me(id: "s1", email: "ola@example.com", displayName: "", direction: .ruPl, reminder: false, aiConsentAt: start)

struct ProfileCase: Sendable, CustomTestStringConvertible {
    let name: String
    let answers: FakeAPI.Answers
    let action: @Sendable @MainActor (Profile) async throws -> Void
    let calls: [String]
    let error: ProfileError?
    let me: Components.Schemas.Me?

    var testDescription: String { name }
}

let profileCases: [ProfileCase] = [
    ProfileCase(
        name: "update stores the answer",
        answers: .init(getMe: [.ok(.init(body: .json(oldMe)))], updateMe: [.ok(.init(body: .json(namedMe)))]),
        action: { try await $0.update(.init(displayName: "Ola")) },
        calls: ["getMe", "updateMe"], error: nil, me: namedMe
    ),
    ProfileCase(
        name: "a rejected update keeps the old profile",
        answers: .init(
            getMe: [.ok(.init(body: .json(oldMe)))],
            updateMe: [.badRequest(.init(body: .json(.init(message: "displayName must have 1 to 40 characters"))))]
        ),
        action: { try await $0.update(.init(displayName: "x")) },
        calls: ["getMe", "updateMe"], error: .rejected("displayName must have 1 to 40 characters"), me: oldMe
    ),
    ProfileCase(
        name: "giving consent loads the time",
        answers: .init(getMe: [.ok(.init(body: .json(oldMe))), .ok(.init(body: .json(consentMe)))], giveAiConsent: [.noContent(.init())]),
        action: { try await $0.giveConsent() },
        calls: ["getMe", "giveAiConsent", "getMe"], error: nil, me: consentMe
    ),
    ProfileCase(
        name: "withdrawing consent loads the profile without it",
        answers: .init(getMe: [.ok(.init(body: .json(consentMe))), .ok(.init(body: .json(oldMe)))], withdrawAiConsent: [.noContent(.init())]),
        action: { try await $0.withdrawConsent() },
        calls: ["getMe", "withdrawAiConsent", "getMe"], error: nil, me: oldMe
    ),
    ProfileCase(
        name: "a failed consent call keeps the profile",
        answers: .init(
            getMe: [.ok(.init(body: .json(oldMe)))],
            giveAiConsent: [.internalServerError(.init(body: .json(.init(message: "internal error"))))]
        ),
        action: { try await $0.giveConsent() },
        calls: ["getMe", "giveAiConsent"], error: .unexpected, me: oldMe
    ),
    ProfileCase(
        name: "deleting the account calls DELETE /v1/me",
        answers: .init(getMe: [.ok(.init(body: .json(oldMe)))], deleteMe: [.noContent(.init())]),
        action: { try await $0.deleteAccount() },
        calls: ["getMe", "deleteMe"], error: nil, me: nil
    ),
    ProfileCase(
        name: "a failed account delete throws deleteFailed",
        answers: .init(
            getMe: [.ok(.init(body: .json(oldMe)))],
            deleteMe: [.internalServerError(.init(body: .json(.init(message: "internal error"))))]
        ),
        action: { try await $0.deleteAccount() },
        calls: ["getMe", "deleteMe"], error: .deleteFailed, me: oldMe
    ),
]

@MainActor
@Test(arguments: profileCases)
func profile(_ c: ProfileCase) async throws {
    let api = FakeAPI(c.answers)
    let profile = Profile(api: api)
    try await profile.load()

    var thrown: ProfileError?
    do {
        try await c.action(profile)
    } catch let error as ProfileError {
        thrown = error
    }

    #expect(thrown == c.error)
    #expect(api.calls == c.calls)
    #expect(profile.me == c.me)
}

struct NameCase: Sendable, CustomTestStringConvertible {
    let name: String
    let input: String
    let result: String?

    var testDescription: String { name }
}

@Test(arguments: [
    NameCase(name: "the name is trimmed", input: "  Ola  ", result: "Ola"),
    NameCase(name: "40 letters with diacritics pass", input: String(repeating: "ż", count: 40), result: String(repeating: "ż", count: 40)),
    NameCase(name: "41 letters are rejected", input: String(repeating: "ż", count: 41), result: nil),
    NameCase(name: "a blank name is rejected", input: "   ", result: nil),
    NameCase(name: "a combining accent counts as a second scalar", input: String(repeating: "e\u{0301}", count: 40), result: nil),
    NameCase(name: "a name with a line break is rejected", input: "Ola\nNowak", result: nil),
    NameCase(name: "a name with a control character is rejected", input: "Ola\u{0007}", result: nil),
    NameCase(name: "a name with a bidi override is rejected", input: "Ola\u{202E}", result: nil),
])
func nameRule(_ c: NameCase) {
    #expect(trimmedName(c.input) == c.result)
}

struct ErrorMessageCase: Sendable, CustomTestStringConvertible {
    let name: String
    let error: any Error
    let message: String

    var testDescription: String { name }
}

@Test(arguments: [
    ErrorMessageCase(name: "a rejected name", error: ProfileError.rejected("displayName must have 1 to 40 characters"), message: "Nazwa musi mieć od 1 do 40 znaków."),
    ErrorMessageCase(name: "a failed account delete", error: ProfileError.deleteFailed, message: "Nie udało się usunąć konta. Spróbuj ponownie."),
    ErrorMessageCase(name: "a failed save", error: ProfileError.unexpected, message: "Nie udało się zapisać zmian."),
    ErrorMessageCase(name: "a rejected group name", error: GroupError.badName, message: "Nazwa musi mieć od 1 do 40 znaków."),
    ErrorMessageCase(name: "a failed group call", error: GroupError.unexpected, message: "Coś poszło nie tak. Spróbuj ponownie."),
    ErrorMessageCase(name: "unauthorized auth error", error: AuthError.unauthorized, message: "Nieprawidłowy e-mail lub hasło."),
    ErrorMessageCase(name: "wrong current password error", error: AuthError.wrongCurrentPassword, message: "Obecne hasło jest nieprawidłowe."),
    ErrorMessageCase(name: "invalid password error", error: AuthError.invalidPassword, message: "Hasło musi mieć od 8 do 128 znaków."),
    ErrorMessageCase(name: "bad auth request error", error: AuthError.badRequest, message: "Sprawdź wpisane dane."),
    ErrorMessageCase(name: "rate limited auth error", error: AuthError.tooManyRequests, message: "Zbyt wiele prób. Spróbuj ponownie później."),
    ErrorMessageCase(name: "service unavailable auth error", error: AuthError.serviceUnavailable, message: "Serwer jest teraz przeciążony. Spróbuj ponownie za chwilę."),
    ErrorMessageCase(name: "unexpected auth response error", error: AuthError.badResponse, message: "Coś poszło nie tak. Spróbuj ponownie."),
    ErrorMessageCase(name: "a refused card", error: CardError.rejected, message: "Sprawdź pola tekstowe."),
    ErrorMessageCase(name: "an archived card", error: CardError.gone, message: "Ta fiszka jest już w archiwum."),
    ErrorMessageCase(name: "a draft that the model refused", error: DraftError.refused, message: "Model AI odmówił odpowiedzi. Zmień zapytanie."),
    ErrorMessageCase(name: "an invalid draft", error: DraftError.invalid, message: "Model AI zwrócił nieprawidłową fiszkę. Spróbuj ponownie."),
    ErrorMessageCase(name: "an unavailable model", error: DraftError.unavailable, message: "Model AI jest teraz niedostępny. Spróbuj ponownie."),
    ErrorMessageCase(name: "a rate limited draft", error: DraftError.tooManyRequests, message: "Zbyt wiele prób. Spróbuj ponownie później."),
    ErrorMessageCase(name: "a draft text that the server refuses", error: DraftError.badText, message: "Sprawdź wpisany tekst."),
    ErrorMessageCase(name: "a grammar check that the model refused", error: GrammarCheckError.refused, message: "Model AI odmówił odpowiedzi. Zmień tekst."),
    ErrorMessageCase(name: "an invalid grammar check", error: GrammarCheckError.invalid, message: "Model AI zwrócił nieprawidłowe fiszki. Spróbuj ponownie."),
    ErrorMessageCase(name: "an unavailable model for a grammar check", error: GrammarCheckError.unavailable, message: "Model AI jest teraz niedostępny. Spróbuj ponownie albo wpisz krótszy tekst."),
    ErrorMessageCase(name: "a rate limited grammar check", error: GrammarCheckError.tooManyRequests, message: "Zbyt wiele prób. Spróbuj ponownie później."),
    ErrorMessageCase(name: "a grammar check text that the server refuses", error: GrammarCheckError.badText, message: "Sprawdź wpisany tekst."),
    ErrorMessageCase(name: "a card that changed on another device", error: StudyError.changed, message: "Fiszka lub wynik się zmieniły."),
    ErrorMessageCase(name: "a rate limited study review", error: StudyError.tooManyRequests, message: "Zbyt wiele prób. Spróbuj ponownie później."),
    ErrorMessageCase(name: "an unavailable model for a grade", error: StudyError.aiUnavailable, message: "Model AI jest teraz niedostępny. Spróbuj ponownie."),
    ErrorMessageCase(name: "a refused notification permission", error: ReminderError.denied, message: "Włącz powiadomienia aplikacji „Jak tam?” w Ustawieniach na iPhonie."),
    ErrorMessageCase(
        name: "no network through the API client",
        error: ClientError(operationID: "updateMe", operationInput: "", causeDescription: "transport", underlyingError: URLError(.notConnectedToInternet)),
        message: "Brak połączenia z internetem."
    ),
])
func profileErrorMessage(_ c: ErrorMessageCase) {
    #expect(errorMessage(c.error) == c.message)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func profileCacheAndStaleLoadGuard() async throws {
    let suite = "test.profile.\(UUID().uuidString)"
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }

    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (release, markRelease) = AsyncStream.makeStream(of: Void.self)
    var updated = grouped
    updated.displayName = "Ola Nowak"
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(alone)))],
            updateMe: [.ok(.init(body: .json(updated)))],
            deleteMe: [.noContent(.init())]
        ),
        holdGetMe: { call in
            guard call == 2 else { return }
            markEntered.yield()
            markEntered.finish()
            for await _ in release { break }
        }
    )

    let profile = Profile(api: api, defaults: defaults)
    #expect(profile.me == nil)
    try await profile.load()
    #expect(profile.me == grouped)

    // New Profile instance hydrates immediately from cache.
    let restored = Profile(api: api, defaults: defaults)
    #expect(restored.me == grouped)

    // Stale getMe completing after updateMe must not overwrite the newer profile.
    let staleLoad = Task { try await profile.load() }
    for await _ in entered { break }
    try await profile.update(.init(displayName: "Ola Nowak"))
    markRelease.yield()
    markRelease.finish()
    try await staleLoad.value
    #expect(profile.me == updated)

    // deleteAccount invalidates the profile and clears the cache.
    try await profile.deleteAccount()
    #expect(profile.me == nil)
    let afterDelete = Profile(api: api, defaults: defaults)
    #expect(afterDelete.me == nil)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func profileInvalidateBlocksStaleLoad() async throws {
    let suite = "test.profile.invalidate.\(UUID().uuidString)"
    let defaults = try #require(UserDefaults(suiteName: suite))
    defer { defaults.removePersistentDomain(forName: suite) }

    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (release, markRelease) = AsyncStream.makeStream(of: Void.self)
    defer { markRelease.finish() }
    let api = FakeAPI(
        .init(getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(grouped)))]),
        holdGetMe: { call in
            guard call == 2 else { return }
            markEntered.yield()
            markEntered.finish()
            for await _ in release { break }
        }
    )

    let profile = Profile(api: api, defaults: defaults)
    try await profile.load()
    let staleLoad = Task { try await profile.load() }
    for await _ in entered { break }
    profile.invalidate()
    markRelease.yield()
    markRelease.finish()
    try await staleLoad.value

    #expect(profile.me == nil)
    #expect(defaults.data(forKey: Profile.cacheKey) == nil)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func profileStaleUpdateDoesNotOverwriteNewerLoad() async throws {
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (release, markRelease) = AsyncStream.makeStream(of: Void.self)
    defer { markRelease.finish() }
    var staleUpdated = grouped
    staleUpdated.displayName = "Stale"
    let api = FakeAPI(
        .init(
            getMe: [.ok(.init(body: .json(grouped))), .ok(.init(body: .json(consentMe)))],
            updateMe: [.ok(.init(body: .json(staleUpdated)))]
        ),
        holdUpdateMe: { _ in
            markEntered.yield()
            markEntered.finish()
            for await _ in release { break }
        }
    )

    let profile = Profile(api: api)
    try await profile.load()
    let staleUpdate = Task { try await profile.update(.init(displayName: "Stale")) }
    for await _ in entered { break }
    try await profile.load()
    markRelease.yield()
    markRelease.finish()
    try await staleUpdate.value

    #expect(profile.me == consentMe)
}
