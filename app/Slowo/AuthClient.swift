import Foundation

/// The tokens of the signed-in user. expiresAt is local time, so a wrong device clock does not change it.
struct Tokens: Codable, Equatable, Sendable {
    var accessToken: String
    var refreshToken: String
    var expiresAt: Date
}

enum AuthError: Error, Equatable {
    case unauthorized
    case wrongCurrentPassword
    case invalidPassword
    case badRequest
    case tooManyRequests
    case serviceUnavailable
    case badResponse
}

/// Calls the backend `/v1/auth/*` endpoints directly without bearer/refresh middleware.
struct AuthClient: Sendable {
    typealias Send = @Sendable (URLRequest) async throws -> (Data, URLResponse)

    private let baseURL: URL
    private let send: Send
    private let now: @Sendable () -> Date

    init(
        baseURL: URL,
        send: @escaping Send = { try await URLSession.shared.data(for: $0) },
        now: @escaping @Sendable () -> Date = Date.init
    ) {
        self.baseURL = baseURL
        self.send = send
        self.now = now
    }

    func login(email: String, password: String) async throws -> Tokens {
        let (data, status) = try await sendJSON(
            path: "v1/auth/login",
            body: LoginBody(email: trimmed(email), password: password)
        )
        switch status {
        case 200:
            return try decodeTokens(from: data)
        case 400:
            throw AuthError.badRequest
        case 401:
            throw AuthError.unauthorized
        case 429:
            throw AuthError.tooManyRequests
        case 503:
            throw AuthError.serviceUnavailable
        default:
            throw AuthError.badResponse
        }
    }

    func refresh(_ refreshToken: String) async throws -> Tokens {
        let (data, status) = try await sendJSON(
            path: "v1/auth/refresh",
            body: RefreshBody(refreshToken: refreshToken)
        )
        switch status {
        case 200:
            return try decodeTokens(from: data)
        case 400:
            throw AuthError.badRequest
        case 401:
            throw AuthError.unauthorized
        case 429:
            throw AuthError.tooManyRequests
        case 503:
            throw AuthError.serviceUnavailable
        default:
            throw AuthError.badResponse
        }
    }

    func logout(_ refreshToken: String) async throws {
        let (_, status) = try await sendJSON(
            path: "v1/auth/logout",
            body: LogoutBody(refreshToken: refreshToken)
        )
        switch status {
        case 204:
            return
        case 400:
            throw AuthError.badRequest
        default:
            throw AuthError.badResponse
        }
    }

    func changePassword(accessToken: String, currentPassword: String, newPassword: String) async throws {
        let (_, status) = try await sendJSON(
            path: "v1/auth/password",
            body: PasswordChangeBody(currentPassword: currentPassword, newPassword: newPassword),
            bearer: accessToken
        )
        switch status {
        case 204:
            return
        case 400:
            throw AuthError.invalidPassword
        case 401:
            throw AuthError.unauthorized
        case 403:
            throw AuthError.wrongCurrentPassword
        case 429:
            throw AuthError.tooManyRequests
        case 503:
            throw AuthError.serviceUnavailable
        default:
            throw AuthError.badResponse
        }
    }

    private func sendJSON<Body: Encodable>(path: String, body: Body, bearer: String? = nil) async throws -> (Data, Int) {
        var request = URLRequest(url: baseURL.appending(path: path, directoryHint: .notDirectory))
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        if let bearer {
            request.setValue("Bearer \(bearer)", forHTTPHeaderField: "Authorization")
        }
        request.httpBody = try JSONEncoder().encode(body)

        let (data, response) = try await send(request)
        guard let status = (response as? HTTPURLResponse)?.statusCode else {
            throw AuthError.badResponse
        }
        return (data, status)
    }

    private func decodeTokens(from data: Data) throws -> Tokens {
        let answer: TokensAnswer
        do {
            answer = try JSONDecoder().decode(TokensAnswer.self, from: data)
        } catch {
            throw AuthError.badResponse
        }
        guard !answer.accessToken.isEmpty, !answer.refreshToken.isEmpty, answer.expiresIn > 0 else {
            throw AuthError.badResponse
        }
        return Tokens(
            accessToken: answer.accessToken,
            refreshToken: answer.refreshToken,
            expiresAt: now().addingTimeInterval(TimeInterval(answer.expiresIn))
        )
    }
}

private struct LoginBody: Encodable {
    let email: String
    let password: String
}

private struct RefreshBody: Encodable {
    let refreshToken: String
}

private struct LogoutBody: Encodable {
    let refreshToken: String
}

private struct PasswordChangeBody: Encodable {
    let currentPassword: String
    let newPassword: String
}

private struct TokensAnswer: Decodable {
    let accessToken: String
    let refreshToken: String
    let expiresIn: Int
}
