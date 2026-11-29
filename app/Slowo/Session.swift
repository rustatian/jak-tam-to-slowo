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

    private let cognito: Cognito
    private let store: TokenStore
    private let now: () -> Date
    private var tokens: Tokens?
    private var refreshing: Task<Tokens, Error>?
    private var refreshID = 0

    /// Cognito answers these when the refresh token is expired, revoked, or rotated out, or the user is deleted.
    private static let signOutErrors: Set = ["NotAuthorizedException", "RefreshTokenReuseException", "UserNotFoundException"]

    init(cognito: Cognito, store: TokenStore, now: @escaping () -> Date = Date.init) {
        self.cognito = cognito
        self.store = store
        self.now = now
        let tokens = try? store.load()
        self.tokens = tokens
        isSignedIn = tokens != nil
    }

    func signIn(email: String, password: String) async throws {
        let tokens = try await cognito.signIn(email: email, password: password)
        refreshing?.cancel()
        refreshing = nil
        refreshID += 1
        try store.save(tokens)
        self.tokens = tokens
        isSignedIn = true
        signedInThisRun = true
    }

    func sendResetCode(email: String) async throws {
        try await cognito.forgotPassword(email: email)
    }

    /// Sets the new password with the code from the email, then signs in with it.
    func resetPassword(email: String, code: String, newPassword: String) async throws {
        try await cognito.confirmForgotPassword(email: email, code: code, newPassword: newPassword)
        try await signIn(email: email, password: newPassword)
    }

    func signUp(email: String, password: String, invitation: String) async throws {
        try await cognito.signUp(email: email, password: password, invitation: invitation)
    }

    func sendSignUpCode(email: String) async throws {
        try await cognito.resendCode(email: email)
    }

    /// Confirms the account with the code from the email, then signs in with the password of the sign-up.
    func confirmSignUp(email: String, code: String, password: String) async throws {
        do {
            try await cognito.confirmSignUp(email: email, code: code)
        } catch CognitoError.service("ExpiredCodeException") {
            // The pool gives this answer also for a confirmed account. Only a confirmed account can sign in.
            do {
                try await signIn(email: email, password: password)
                return
            } catch is CognitoError {
                throw CognitoError.service("ExpiredCodeException")
            }
        }
        try await signIn(email: email, password: password)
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
                let fresh = try await cognito.refresh(refreshToken)
                guard isSignedIn, self.refreshID == id, self.tokens?.refreshToken == refreshToken else {
                    throw SessionError.signedOut
                }
                try store.save(fresh)
                self.tokens = fresh
                return fresh
            } catch CognitoError.service(let type) where Self.signOutErrors.contains(type) {
                if self.refreshID == id, self.tokens?.refreshToken == refreshToken {
                    signOut()
                }
                throw CognitoError.service(type)
            }
        }
        refreshing = refresh
        return try await refresh.value.accessToken
    }

    /// Revokes the refresh token at Cognito, then signs out. Without network the user is still out.
    func logOut() async {
        if let refreshToken = tokens?.refreshToken {
            try? await cognito.revoke(refreshToken)
        }
        signOut()
    }

    /// Deletes the account in Cognito, then signs out. A user that Cognito already deleted still signs out.
    func deleteAccount() async throws {
        let token = try await validAccessToken()
        do {
            try await cognito.deleteUser(accessToken: token)
        } catch CognitoError.service("UserNotFoundException") {
            // A previous try may have deleted the Cognito user before clearing the local tokens.
        } catch CognitoError.service("NotAuthorizedException") {
            signOut()
            throw CognitoError.service("NotAuthorizedException")
        }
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
