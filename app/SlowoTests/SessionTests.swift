import Foundation
import Testing

@testable import Slowo

struct SessionCase: Sendable, CustomTestStringConvertible {
    enum Outcome: Equatable, Sendable {
        case token(String)
        case auth(AuthError)
        case offline
    }

    let name: String
    let expiresIn: TimeInterval
    let fake: FakeAuthClient
    let callers: Int
    let outcome: Outcome
    let refreshCalls: Int
    let signedIn: Bool
    let stored: Tokens?

    var testDescription: String { name }
}

let rotated = #"{"accessToken":"a2","refreshToken":"r2","expiresIn":3600}"#
let refreshed = Tokens(accessToken: "a2", refreshToken: "r2", expiresAt: start.addingTimeInterval(3600))

let sessionCases: [SessionCase] = [
    SessionCase(
        name: "fresh token is used without a refresh",
        expiresIn: 30 * 60, fake: FakeAuthClient(answer: rotated), callers: 1,
        outcome: .token("a1"), refreshCalls: 0, signedIn: true,
        stored: Tokens(accessToken: "a1", refreshToken: "r1", expiresAt: start.addingTimeInterval(30 * 60))
    ),
    SessionCase(
        name: "expiring token is refreshed and saved",
        expiresIn: 4 * 60, fake: FakeAuthClient(answer: rotated), callers: 1,
        outcome: .token("a2"), refreshCalls: 1, signedIn: true, stored: refreshed
    ),
    SessionCase(
        name: "unauthorized refresh signs out",
        expiresIn: 4 * 60, fake: FakeAuthClient(status: 401, answer: #"{"message":"unauthorized"}"#), callers: 1,
        outcome: .auth(.unauthorized), refreshCalls: 1, signedIn: false, stored: nil
    ),
    SessionCase(
        name: "bad request refresh signs out",
        expiresIn: 4 * 60, fake: FakeAuthClient(status: 400, answer: #"{"message":"refreshToken is required"}"#), callers: 1,
        outcome: .auth(.badRequest), refreshCalls: 1, signedIn: false, stored: nil
    ),
    SessionCase(
        name: "rate-limited refresh keeps the session",
        expiresIn: 4 * 60, fake: FakeAuthClient(status: 429, answer: #"{"message":"too many requests"}"#), callers: 1,
        outcome: .auth(.tooManyRequests), refreshCalls: 1, signedIn: true,
        stored: Tokens(accessToken: "a1", refreshToken: "r1", expiresAt: start.addingTimeInterval(4 * 60))
    ),
    SessionCase(
        name: "network failure keeps the session",
        expiresIn: 4 * 60, fake: FakeAuthClient(failure: URLError(.notConnectedToInternet)), callers: 1,
        outcome: .offline, refreshCalls: 1, signedIn: true,
        stored: Tokens(accessToken: "a1", refreshToken: "r1", expiresAt: start.addingTimeInterval(4 * 60))
    ),
]

private func outcome(_ call: () async throws -> String) async -> SessionCase.Outcome {
    do {
        return .token(try await call())
    } catch let error as AuthError {
        return .auth(error)
    } catch {
        return .offline
    }
}

@MainActor
@Test(arguments: sessionCases)
func session(_ c: SessionCase) async throws {
    let store = TokenStore(service: "test." + UUID().uuidString)
    defer { try? store.delete() }
    try store.save(Tokens(accessToken: "a1", refreshToken: "r1", expiresAt: start.addingTimeInterval(c.expiresIn)))
    let session = Session(auth: c.fake.client(now: { start }), store: store, now: { start })

    let outcomes = await withTaskGroup(of: SessionCase.Outcome.self) { group in
        for _ in 0..<c.callers {
            group.addTask { await outcome { try await session.validAccessToken() } }
        }
        var outcomes: [SessionCase.Outcome] = []
        for await outcome in group {
            outcomes.append(outcome)
        }
        return outcomes
    }

    #expect(outcomes == Array(repeating: c.outcome, count: c.callers))
    #expect(c.fake.requests.count == c.refreshCalls)
    #expect(session.isSignedIn == c.signedIn)
    #expect(try store.load() == c.stored)
}

@MainActor
@Test func signInSavesTheTokens() async throws {
    let store = TokenStore(service: "test." + UUID().uuidString)
    defer { try? store.delete() }
    let fake = FakeAuthClient(answer: #"{"accessToken":"a1","refreshToken":"r1","expiresIn":3600}"#)
    let session = Session(auth: fake.client(now: { start }), store: store, now: { start })
    #expect(session.isSignedIn == false)
    #expect(session.signedInThisRun == false)

    try await session.signIn(email: "ola@example.com", password: "Haslo-1a")

    #expect(session.isSignedIn)
    #expect(session.signedInThisRun)
    #expect(try store.load() == Tokens(accessToken: "a1", refreshToken: "r1", expiresAt: start.addingTimeInterval(3600)))
}

@MainActor
@Test func signedOutHasNoToken() async throws {
    let store = TokenStore(service: "test." + UUID().uuidString)
    defer { try? store.delete() }
    let session = Session(auth: FakeAuthClient().client(now: { start }), store: store, now: { start })

    await #expect(throws: SessionError.signedOut) {
        try await session.validAccessToken()
    }
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func twoCallersShareOneRefresh() async throws {
    let store = TokenStore(service: "test." + UUID().uuidString)
    defer { try? store.delete() }
    try store.save(Tokens(accessToken: "a1", refreshToken: "r1", expiresAt: start.addingTimeInterval(4 * 60)))
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (release, markRelease) = AsyncStream.makeStream(of: Void.self)
    let fake = FakeAuthClient(answer: rotated, holdRequest: { _ in
        markEntered.yield()
        markEntered.finish()
        for await _ in release { break }
    })
    let session = Session(auth: fake.client(now: { start }), store: store, now: { start })

    let first = Task { try await session.validAccessToken() }
    for await _ in entered { break }
    let second = Task { try await session.validAccessToken() }
    await Task.yield()
    await Task.yield()
    markRelease.yield()
    markRelease.finish()

    #expect(try await first.value == "a2")
    #expect(try await second.value == "a2")
    #expect(fake.requests.count == 1)
    #expect(session.isSignedIn)
    #expect(try store.load() == refreshed)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func signOutDuringRefreshDoesNotOverwriteNextSignIn() async throws {
    let store = TokenStore(service: "test." + UUID().uuidString)
    defer { try? store.delete() }
    try store.save(Tokens(accessToken: "a1", refreshToken: "r1", expiresAt: start.addingTimeInterval(4 * 60)))
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (signal, release) = AsyncStream<Void>.makeStream()
    let secondSignIn = #"{"accessToken":"a3","refreshToken":"r3","expiresIn":3600}"#
    let auth = AuthClient(
        baseURL: URL(string: "https://api.test")!,
        send: { request in
            let response = HTTPURLResponse(url: request.url!, statusCode: 200, httpVersion: nil, headerFields: nil)!
            if request.url?.path == "/v1/auth/refresh" {
                markEntered.yield()
                markEntered.finish()
                for await _ in signal {}
                return (Data(rotated.utf8), response)
            }
            return (Data(secondSignIn.utf8), response)
        },
        now: { start }
    )
    let session = Session(auth: auth, store: store, now: { start })

    let stale = Task { try await session.validAccessToken() }
    for await _ in entered { break }
    session.signOut()
    try await session.signIn(email: "ola@example.com", password: "Haslo-1a")
    release.finish()

    await #expect(throws: SessionError.signedOut) {
        _ = try await stale.value
    }
    #expect(session.isSignedIn)
    #expect(try store.load() == Tokens(accessToken: "a3", refreshToken: "r3", expiresAt: start.addingTimeInterval(3600)))
}

@MainActor
@Test func signOutIfCurrentIgnoresStaleAccessToken() async throws {
    let store = TokenStore(service: "test." + UUID().uuidString)
    defer { try? store.delete() }
    let fake = FakeAuthClient(answer: #"{"accessToken":"a2","refreshToken":"r2","expiresIn":3600}"#)
    let session = Session(auth: fake.client(now: { start }), store: store, now: { start })
    try await session.signIn(email: "ola@example.com", password: "Haslo-1a")

    session.signOutIfCurrent(accessToken: "a1")
    #expect(session.isSignedIn)
    #expect(try store.load()?.accessToken == "a2")

    session.signOutIfCurrent(accessToken: "a2")
    #expect(!session.isSignedIn)
    #expect(try store.load() == nil)
}

struct LogOutCase: Sendable, CustomTestStringConvertible {
    let name: String
    let fake: FakeAuthClient

    var testDescription: String { name }
}

@MainActor
@Test(arguments: [
    LogOutCase(name: "log out revokes the refresh token", fake: FakeAuthClient(status: 204, answer: "")),
    LogOutCase(name: "log out without network still signs out", fake: FakeAuthClient(failure: URLError(.notConnectedToInternet))),
])
func logOut(_ c: LogOutCase) async throws {
    let store = TokenStore(service: "test." + UUID().uuidString)
    defer { try? store.delete() }
    try store.save(Tokens(accessToken: "a1", refreshToken: "r1", expiresAt: start.addingTimeInterval(3600)))
    let session = Session(auth: c.fake.client(now: { start }), store: store, now: { start })

    await session.logOut()

    #expect(c.fake.requests.map { $0.url?.path } == ["/v1/auth/logout"])
    #expect(session.isSignedIn == false)
    #expect(try store.load() == nil)
}

struct ChangePasswordCase: Sendable, CustomTestStringConvertible {
    enum Outcome: Equatable, Sendable {
        case done
        case auth(AuthError)
        case offline
    }

    let name: String
    let expiresIn: TimeInterval
    let steps: [FakeAuthClient.Step]
    let paths: [String]
    let outcome: Outcome
    let signedIn: Bool
    let stored: Tokens?

    var testDescription: String { name }
}

let freshStored = Tokens(accessToken: "a1", refreshToken: "r1", expiresAt: start.addingTimeInterval(3600))

@MainActor
@Test(arguments: [
    ChangePasswordCase(
        name: "change password succeeds with fresh token",
        expiresIn: 3600,
        steps: [FakeAuthClient.Step(status: 204, answer: "")],
        paths: ["/v1/auth/password"],
        outcome: .done,
        signedIn: true,
        stored: freshStored
    ),
    ChangePasswordCase(
        name: "change password refreshes an expiring token first",
        expiresIn: 4 * 60,
        steps: [FakeAuthClient.Step(status: 200, answer: rotated), FakeAuthClient.Step(status: 204, answer: "")],
        paths: ["/v1/auth/refresh", "/v1/auth/password"],
        outcome: .done,
        signedIn: true,
        stored: refreshed
    ),
    ChangePasswordCase(
        name: "wrong current password keeps the session",
        expiresIn: 3600,
        steps: [FakeAuthClient.Step(status: 403, answer: #"{"message":"current password is incorrect"}"#)],
        paths: ["/v1/auth/password"],
        outcome: .auth(.wrongCurrentPassword),
        signedIn: true,
        stored: freshStored
    ),
    ChangePasswordCase(
        name: "invalid new password keeps the session",
        expiresIn: 3600,
        steps: [FakeAuthClient.Step(status: 400, answer: #"{"message":"newPassword must have 8 to 128 characters"}"#)],
        paths: ["/v1/auth/password"],
        outcome: .auth(.invalidPassword),
        signedIn: true,
        stored: freshStored
    ),
    ChangePasswordCase(
        name: "unauthorized response signs out",
        expiresIn: 3600,
        steps: [FakeAuthClient.Step(status: 401, answer: #"{"message":"unauthorized"}"#)],
        paths: ["/v1/auth/password"],
        outcome: .auth(.unauthorized),
        signedIn: false,
        stored: nil
    ),
    ChangePasswordCase(
        name: "network failure keeps the session",
        expiresIn: 3600,
        steps: [FakeAuthClient.Step(failure: URLError(.notConnectedToInternet))],
        paths: ["/v1/auth/password"],
        outcome: .offline,
        signedIn: true,
        stored: freshStored
    ),
])
func changePassword(_ c: ChangePasswordCase) async throws {
    let store = TokenStore(service: "test." + UUID().uuidString)
    defer { try? store.delete() }
    try store.save(Tokens(accessToken: "a1", refreshToken: "r1", expiresAt: start.addingTimeInterval(c.expiresIn)))
    let fake = FakeAuthClient(steps: c.steps)
    let session = Session(auth: fake.client(now: { start }), store: store, now: { start })

    let outcome: ChangePasswordCase.Outcome
    do {
        try await session.changePassword(currentPassword: "old-password", newPassword: "new-password-1")
        outcome = .done
    } catch let error as AuthError {
        outcome = .auth(error)
    } catch is URLError {
        outcome = .offline
    }

    #expect(fake.requests.compactMap { $0.url?.path } == c.paths)
    #expect(outcome == c.outcome)
    #expect(session.isSignedIn == c.signedIn)
    #expect(try store.load() == c.stored)
}
