import Foundation
import HTTPTypes
import OpenAPIRuntime

/// Puts the access token on each API request, and signs out when the API answers 401.
struct AuthMiddleware: ClientMiddleware {
    let session: Session

    func intercept(
        _ request: HTTPRequest,
        body: HTTPBody?,
        baseURL: URL,
        operationID: String,
        next: @concurrent @Sendable (HTTPRequest, HTTPBody?, URL) async throws -> (HTTPResponse, HTTPBody?)
    ) async throws -> (HTTPResponse, HTTPBody?) {
        var request = request
        let token = try await session.validAccessToken()
        request.headerFields[.authorization] = "Bearer " + token
        let (response, responseBody) = try await next(request, body, baseURL)
        // Only sign out when the rejected token is still the active session token.
        if response.status == .unauthorized {
            await session.signOutIfCurrent(accessToken: token)
        }
        return (response, responseBody)
    }
}
