import Foundation
import Observation
import UIKit
import UserNotifications

/// Requests an APNs device token from iOS.
protocol RemoteNotificationRegistrar: Sendable {
    @MainActor func registerForRemoteNotifications()
}

struct ApplicationNotificationRegistrar: RemoteNotificationRegistrar {
    @MainActor func registerForRemoteNotifications() {
        UIApplication.shared.registerForRemoteNotifications()
    }
}

/// Registers and removes the iOS APNs device token for the signed-in learner.
@MainActor
@Observable
final class PushRegistration {
    static var currentEnvironment: Components.Schemas.DeviceEnvironment {
        #if DEBUG
        .sandbox
        #else
        .production
        #endif
    }

    nonisolated static func hexToken(from data: Data) -> String {
        var result = ""
        result.reserveCapacity(data.count * 2)
        for byte in data {
            if byte < 16 {
                result.append("0")
            }
            result.append(String(byte, radix: 16))
        }
        return result
    }

    private(set) var deviceToken: String?
    private(set) var registeredToken: String?

    private let api: any APIProtocol
    private let notifications: any Notifications
    private let registrar: any RemoteNotificationRegistrar
    private let environment: Components.Schemas.DeviceEnvironment
    private var isSignedIn = false
    private var signInGeneration = 0
    private var inFlightToken: String?

    init(
        api: any APIProtocol,
        notifications: any Notifications = UNUserNotificationCenter.current(),
        registrar: any RemoteNotificationRegistrar = ApplicationNotificationRegistrar(),
        environment: Components.Schemas.DeviceEnvironment = currentEnvironment
    ) {
        self.api = api
        self.notifications = notifications
        self.registrar = registrar
        self.environment = environment
    }

    /// Starts remote notification registration after a learner signs in.
    func didSignIn() async {
        signInGeneration &+= 1
        isSignedIn = true
        registeredToken = nil
        inFlightToken = nil
        await registerIfAuthorized()
    }

    /// Asks iOS for an APNs device token when notification permission is granted, and uploads any cached token.
    func registerIfAuthorized() async {
        let gen = signInGeneration
        let status = await notifications.authorizationStatus()
        guard signInGeneration == gen, isSignedIn else { return }
        guard status == .authorized || status == .provisional || status == .ephemeral else { return }
        registrar.registerForRemoteNotifications()
        await sync()
    }

    /// Stores the APNs token from UIApplicationDelegate and uploads it while a learner is signed in.
    func didRegister(deviceToken data: Data) async {
        let token = Self.hexToken(from: data)
        guard token.count >= 64, token.count <= 200 else { return }
        deviceToken = token
        await sync()
    }

    /// Removes the current device token from the backend before signing out.
    func unregister() async {
        let token = registeredToken ?? deviceToken
        signInGeneration &+= 1
        isSignedIn = false
        registeredToken = nil
        inFlightToken = nil
        guard let token else { return }
        _ = try? await api.deleteDevice(.init(path: .init(token: token)))
    }

    /// Clears registration state after sign-out while keeping the physical token for the next sign-in.
    func didSignOut() {
        signInGeneration &+= 1
        isSignedIn = false
        registeredToken = nil
        inFlightToken = nil
    }

    private func sync() async {
        while isSignedIn, let token = deviceToken, registeredToken != token, inFlightToken == nil {
            let gen = signInGeneration
            inFlightToken = token
            let response = try? await api.registerDevice(
                .init(path: .init(token: token), body: .json(.init(environment: environment)))
            )
            guard signInGeneration == gen else { return }
            inFlightToken = nil
            guard isSignedIn else { return }
            if case .noContent = response, deviceToken == token {
                registeredToken = token
                return
            }
            if deviceToken == token {
                return
            }
        }
    }
}
