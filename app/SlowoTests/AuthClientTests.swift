import Foundation
import Testing

@testable import Slowo

struct AuthClientCase: Sendable, CustomTestStringConvertible {
    enum Outcome: Equatable, Sendable {
        case tokens(Tokens)
        case done
        case error(AuthError)
    }

    let name: String
    let call: @Sendable (AuthClient) async throws -> Tokens?
    let status: Int
    let answer: String
    let path: String
    var bearer: String? = nil
    let body: String
    let outcome: Outcome

    var testDescription: String { name }
}

let loginAnswer = #"{"accessToken":"a1","refreshToken":"r1","expiresIn":3600}"#
let refreshAnswer = #"{"accessToken":"a2","refreshToken":"r2","expiresIn":1800}"#

let authClientCases: [AuthClientCase] = [
    AuthClientCase(
        name: "login returns tokens and trims email",
        call: { try await $0.login(email: " ola@example.com\n", password: "Haslo-1a") },
        status: 200,
        answer: loginAnswer,
        path: "/v1/auth/login",
        body: #"{"email":"ola@example.com","password":"Haslo-1a"}"#,
        outcome: .tokens(Tokens(accessToken: "a1", refreshToken: "r1", expiresAt: start.addingTimeInterval(3600)))
    ),
    AuthClientCase(
        name: "login 400 throws badRequest",
        call: { try await $0.login(email: "ola@example.com", password: "") },
        status: 400,
        answer: #"{"message":"email and password are required"}"#,
        path: "/v1/auth/login",
        body: #"{"email":"ola@example.com","password":""}"#,
        outcome: .error(.badRequest)
    ),
    AuthClientCase(
        name: "login 401 throws unauthorized",
        call: { try await $0.login(email: "ola@example.com", password: "wrong") },
        status: 401,
        answer: #"{"message":"invalid email or password"}"#,
        path: "/v1/auth/login",
        body: #"{"email":"ola@example.com","password":"wrong"}"#,
        outcome: .error(.unauthorized)
    ),
    AuthClientCase(
        name: "login 429 throws tooManyRequests",
        call: { try await $0.login(email: "ola@example.com", password: "Haslo-1a") },
        status: 429,
        answer: #"{"message":"too many requests"}"#,
        path: "/v1/auth/login",
        body: #"{"email":"ola@example.com","password":"Haslo-1a"}"#,
        outcome: .error(.tooManyRequests)
    ),
    AuthClientCase(
        name: "login 503 throws serviceUnavailable",
        call: { try await $0.login(email: "ola@example.com", password: "Haslo-1a") },
        status: 503,
        answer: #"{"message":"server busy"}"#,
        path: "/v1/auth/login",
        body: #"{"email":"ola@example.com","password":"Haslo-1a"}"#,
        outcome: .error(.serviceUnavailable)
    ),
    AuthClientCase(
        name: "login 500 throws badResponse",
        call: { try await $0.login(email: "ola@example.com", password: "Haslo-1a") },
        status: 500,
        answer: #"{"message":"internal error"}"#,
        path: "/v1/auth/login",
        body: #"{"email":"ola@example.com","password":"Haslo-1a"}"#,
        outcome: .error(.badResponse)
    ),
    AuthClientCase(
        name: "login malformed JSON throws badResponse",
        call: { try await $0.login(email: "ola@example.com", password: "Haslo-1a") },
        status: 200,
        answer: "<html></html>",
        path: "/v1/auth/login",
        body: #"{"email":"ola@example.com","password":"Haslo-1a"}"#,
        outcome: .error(.badResponse)
    ),
    AuthClientCase(
        name: "login empty token throws badResponse",
        call: { try await $0.login(email: "ola@example.com", password: "Haslo-1a") },
        status: 200,
        answer: #"{"accessToken":"","refreshToken":"r1","expiresIn":3600}"#,
        path: "/v1/auth/login",
        body: #"{"email":"ola@example.com","password":"Haslo-1a"}"#,
        outcome: .error(.badResponse)
    ),
    AuthClientCase(
        name: "login non-positive expiresIn throws badResponse",
        call: { try await $0.login(email: "ola@example.com", password: "Haslo-1a") },
        status: 200,
        answer: #"{"accessToken":"a1","refreshToken":"r1","expiresIn":0}"#,
        path: "/v1/auth/login",
        body: #"{"email":"ola@example.com","password":"Haslo-1a"}"#,
        outcome: .error(.badResponse)
    ),
    AuthClientCase(
        name: "refresh 200 returns rotated tokens",
        call: { try await $0.refresh("r1") },
        status: 200,
        answer: refreshAnswer,
        path: "/v1/auth/refresh",
        body: #"{"refreshToken":"r1"}"#,
        outcome: .tokens(Tokens(accessToken: "a2", refreshToken: "r2", expiresAt: start.addingTimeInterval(1800)))
    ),
    AuthClientCase(
        name: "refresh 400 throws badRequest",
        call: { try await $0.refresh("") },
        status: 400,
        answer: #"{"message":"refreshToken is required"}"#,
        path: "/v1/auth/refresh",
        body: #"{"refreshToken":""}"#,
        outcome: .error(.badRequest)
    ),
    AuthClientCase(
        name: "refresh 401 throws unauthorized",
        call: { try await $0.refresh("r1") },
        status: 401,
        answer: #"{"message":"unauthorized"}"#,
        path: "/v1/auth/refresh",
        body: #"{"refreshToken":"r1"}"#,
        outcome: .error(.unauthorized)
    ),
    AuthClientCase(
        name: "refresh 429 throws tooManyRequests",
        call: { try await $0.refresh("r1") },
        status: 429,
        answer: #"{"message":"too many requests"}"#,
        path: "/v1/auth/refresh",
        body: #"{"refreshToken":"r1"}"#,
        outcome: .error(.tooManyRequests)
    ),
    AuthClientCase(
        name: "refresh 503 throws serviceUnavailable",
        call: { try await $0.refresh("r1") },
        status: 503,
        answer: #"{"message":"server busy"}"#,
        path: "/v1/auth/refresh",
        body: #"{"refreshToken":"r1"}"#,
        outcome: .error(.serviceUnavailable)
    ),
    AuthClientCase(
        name: "logout 204 succeeds",
        call: {
            try await $0.logout("r1")
            return nil
        },
        status: 204,
        answer: "",
        path: "/v1/auth/logout",
        body: #"{"refreshToken":"r1"}"#,
        outcome: .done
    ),
    AuthClientCase(
        name: "logout 400 throws badRequest",
        call: {
            try await $0.logout("")
            return nil
        },
        status: 400,
        answer: #"{"message":"refreshToken is required"}"#,
        path: "/v1/auth/logout",
        body: #"{"refreshToken":""}"#,
        outcome: .error(.badRequest)
    ),
    AuthClientCase(
        name: "logout 500 throws badResponse",
        call: {
            try await $0.logout("r1")
            return nil
        },
        status: 500,
        answer: #"{"message":"internal error"}"#,
        path: "/v1/auth/logout",
        body: #"{"refreshToken":"r1"}"#,
        outcome: .error(.badResponse)
    ),
    AuthClientCase(
        name: "changePassword 204 sends bearer and body",
        call: {
            try await $0.changePassword(accessToken: "a1", currentPassword: "old", newPassword: "new-password")
            return nil
        },
        status: 204,
        answer: "",
        path: "/v1/auth/password",
        bearer: "Bearer a1",
        body: #"{"currentPassword":"old","newPassword":"new-password"}"#,
        outcome: .done
    ),
    AuthClientCase(
        name: "changePassword 400 throws invalidPassword",
        call: {
            try await $0.changePassword(accessToken: "a1", currentPassword: "old", newPassword: "short")
            return nil
        },
        status: 400,
        answer: #"{"message":"newPassword must have 8 to 128 characters"}"#,
        path: "/v1/auth/password",
        bearer: "Bearer a1",
        body: #"{"currentPassword":"old","newPassword":"short"}"#,
        outcome: .error(.invalidPassword)
    ),
    AuthClientCase(
        name: "changePassword 401 throws unauthorized",
        call: {
            try await $0.changePassword(accessToken: "a1", currentPassword: "old", newPassword: "new-password")
            return nil
        },
        status: 401,
        answer: #"{"message":"unauthorized"}"#,
        path: "/v1/auth/password",
        bearer: "Bearer a1",
        body: #"{"currentPassword":"old","newPassword":"new-password"}"#,
        outcome: .error(.unauthorized)
    ),
    AuthClientCase(
        name: "changePassword 403 throws wrongCurrentPassword",
        call: {
            try await $0.changePassword(accessToken: "a1", currentPassword: "bad", newPassword: "new-password")
            return nil
        },
        status: 403,
        answer: #"{"message":"current password is incorrect"}"#,
        path: "/v1/auth/password",
        bearer: "Bearer a1",
        body: #"{"currentPassword":"bad","newPassword":"new-password"}"#,
        outcome: .error(.wrongCurrentPassword)
    ),
    AuthClientCase(
        name: "changePassword 429 throws tooManyRequests",
        call: {
            try await $0.changePassword(accessToken: "a1", currentPassword: "old", newPassword: "new-password")
            return nil
        },
        status: 429,
        answer: #"{"message":"too many requests"}"#,
        path: "/v1/auth/password",
        bearer: "Bearer a1",
        body: #"{"currentPassword":"old","newPassword":"new-password"}"#,
        outcome: .error(.tooManyRequests)
    ),
    AuthClientCase(
        name: "changePassword 503 throws serviceUnavailable",
        call: {
            try await $0.changePassword(accessToken: "a1", currentPassword: "old", newPassword: "new-password")
            return nil
        },
        status: 503,
        answer: #"{"message":"server busy"}"#,
        path: "/v1/auth/password",
        bearer: "Bearer a1",
        body: #"{"currentPassword":"old","newPassword":"new-password"}"#,
        outcome: .error(.serviceUnavailable)
    ),
]

@Test(arguments: authClientCases)
func authClient(_ c: AuthClientCase) async throws {
    let fake = FakeAuthClient(status: c.status, answer: c.answer)
    let outcome: AuthClientCase.Outcome
    do {
        outcome = try await c.call(fake.client(now: { start })).map(AuthClientCase.Outcome.tokens) ?? .done
    } catch let error as AuthError {
        outcome = .error(error)
    }
    #expect(outcome == c.outcome)

    let request = try #require(fake.requests.first)
    #expect(request.httpMethod == "POST")
    #expect(request.url == URL(string: "https://api.test" + c.path))
    #expect(request.value(forHTTPHeaderField: "Content-Type") == "application/json")
    #expect(request.value(forHTTPHeaderField: "Authorization") == c.bearer)
    let requestBody = try #require(request.httpBody)
    let sentJSON = try JSONSerialization.jsonObject(with: requestBody)
    let expectedJSON = try JSONSerialization.jsonObject(with: Data(c.body.utf8))
    let sent = try #require(sentJSON as? NSDictionary)
    let expected = try #require(expectedJSON as? NSDictionary)
    #expect(sent == expected)
}
