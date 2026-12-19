import Foundation
import Observation

enum SessionError: Error {
    case signedOut
}

/// The signed-in state and the tokens of the user.
@MainActor
@Observable
final class Session {
    private(set) var isSignedIn: Bool
    /// The user typed the password in this run of the app; a launch with stored tokens leaves it false.
    private(set) var signedInThisRun = false

    private let auth: AuthClient
    private let store: TokenStore
    private let now: () -> Date
    private var tokens: Tokens?
    private var refreshing: Task<Tokens, Error>?
    private var refreshID = 0

    init(auth: AuthClient, store: TokenStore, now: @escaping () -> Date = Date.init) {
        self.auth = auth
        self.store = store
        self.now = now
        let tokens = try? store.load()
        self.tokens = tokens
        isSignedIn = tokens != nil
    }

    func signIn(email: String, password: String) async throws {
        let tokens = try await auth.login(email: email, password: password)
        refreshing?.cancel()
        refreshing = nil
        refreshID += 1
        try store.save(tokens)
        self.tokens = tokens
        isSignedIn = true
        signedInThisRun = true
    }

    /// Returns an access token with more than 5 minutes left. Callers that come during a refresh wait for it.
    func validAccessToken() async throws -> String {
        guard let tokens else {
            throw SessionError.signedOut
        }
        if tokens.expiresAt.timeIntervalSince(now()) > 5 * 60 {
            return tokens.accessToken
        }
        let refreshToken = tokens.refreshToken
        let id = refreshID
        let refresh = refreshing ?? Task {
            defer {
                if self.refreshID == id {
                    refreshing = nil
                }
            }
            do {
                let fresh = try await auth.refresh(refreshToken)
                guard isSignedIn, self.refreshID == id, self.tokens?.refreshToken == refreshToken else {
                    throw SessionError.signedOut
                }
                try store.save(fresh)
                self.tokens = fresh
                return fresh
            } catch let error as AuthError where error == .unauthorized || error == .badRequest {
                if self.refreshID == id, self.tokens?.refreshToken == refreshToken {
                    signOut()
                }
                throw error
            }
        }
        refreshing = refresh
        return try await refresh.value.accessToken
    }

    /// Changes the signed-in user's password and signs out locally if the server rejects the current access token.
    func changePassword(currentPassword: String, newPassword: String) async throws {
        let token = try await validAccessToken()
        do {
            try await auth.changePassword(accessToken: token, currentPassword: currentPassword, newPassword: newPassword)
        } catch AuthError.unauthorized {
            signOutIfCurrent(accessToken: token)
            throw AuthError.unauthorized
        }
    }

    /// Revokes the refresh token on the server, then signs out if no newer sign-in happened in the meantime.
    func logOut() async {
        let id = refreshID
        if let refreshToken = tokens?.refreshToken {
            try? await auth.logout(refreshToken)
        }
        guard refreshID == id else { return }
        signOut()
    }

    /// Signs out only if `accessToken` is still the active session token, preventing stale 401 responses from dropping a newer session.
    func signOutIfCurrent(accessToken: String) {
        guard tokens?.accessToken == accessToken else { return }
        signOut()
    }

    func signOut() {
        refreshing?.cancel()
        refreshing = nil
        refreshID += 1
        try? store.delete()
        tokens = nil
        isSignedIn = false
    }
}
