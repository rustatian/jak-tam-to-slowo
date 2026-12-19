import Foundation
import Synchronization
import Testing
import UserNotifications

@testable import Slowo

private final class FakeRegistrar: RemoteNotificationRegistrar {
    private let count = Mutex(0)

    var calls: Int { count.withLock { $0 } }

    @MainActor
    func registerForRemoteNotifications() {
        count.withLock { $0 += 1 }
    }
}

private let sampleTokenData = Data((0..<32).map { UInt8($0) })
private let sampleTokenHex = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
private let secondTokenData = Data(repeating: 0xab, count: 32)
private let secondTokenHex = String(repeating: "ab", count: 32)

@Test
func hexTokenEncodesLowercaseHexWithLeadingZeroes() {
    #expect(PushRegistration.hexToken(from: sampleTokenData) == sampleTokenHex)
}

struct SignInRegistrationCase: Sendable, CustomTestStringConvertible {
    let name: String
    let status: UNAuthorizationStatus
    let expectedCalls: Int

    var testDescription: String { name }
}

@MainActor
@Test(arguments: [
    SignInRegistrationCase(name: "authorized registers for remote notifications", status: .authorized, expectedCalls: 1),
    SignInRegistrationCase(name: "provisional registers for remote notifications", status: .provisional, expectedCalls: 1),
    SignInRegistrationCase(name: "notDetermined skips remote registration", status: .notDetermined, expectedCalls: 0),
    SignInRegistrationCase(name: "denied skips remote registration", status: .denied, expectedCalls: 0),
])
func didSignInRegistersForRemoteNotificationsOnlyWhenAuthorized(_ c: SignInRegistrationCase) async {
    let api = FakeAPI(.init())
    let notifications = FakeNotifications(status: c.status)
    let registrar = FakeRegistrar()
    let push = PushRegistration(api: api, notifications: notifications, registrar: registrar, environment: .sandbox)

    await push.didSignIn()
    #expect(registrar.calls == c.expectedCalls)
    #expect(api.calls.isEmpty)
}

@MainActor
@Test
func didRegisterUploadsTokenOnceAndIgnoresShortTokens() async {
    let api = FakeAPI(.init(
        registerDevice: [.noContent(.init()), .noContent(.init())]
    ))
    let notifications = FakeNotifications(status: .authorized)
    let registrar = FakeRegistrar()
    let push = PushRegistration(api: api, notifications: notifications, registrar: registrar, environment: .production)

    await push.didSignIn()
    await push.didRegister(deviceToken: Data([0x01, 0x02]))
    #expect(api.calls.isEmpty)
    #expect(push.deviceToken == nil)

    await push.didRegister(deviceToken: sampleTokenData)
    await push.didRegister(deviceToken: sampleTokenData)
    #expect(push.deviceToken == sampleTokenHex)
    #expect(push.registeredToken == sampleTokenHex)
    #expect(api.inputs == ["registerDevice \(sampleTokenHex) production"])

    // A rotated APNs token uploads again.
    await push.didRegister(deviceToken: secondTokenData)
    #expect(push.registeredToken == secondTokenHex)
    #expect(api.inputs == [
        "registerDevice \(sampleTokenHex) production",
        "registerDevice \(secondTokenHex) production",
    ])
}

@MainActor
@Test
func tokenArrivingBeforeSignInUploadsOnSignInAndRetriesAfterFailure() async {
    let api = FakeAPI(.init(
        registerDevice: [
            .internalServerError(.init(body: .json(.init(message: "down")))),
            .noContent(.init()),
        ]
    ))
    let notifications = FakeNotifications(status: .authorized)
    let registrar = FakeRegistrar()
    let push = PushRegistration(api: api, notifications: notifications, registrar: registrar, environment: .sandbox)

    // Token arrives before sign-in: cached locally, no API call yet.
    await push.didRegister(deviceToken: sampleTokenData)
    #expect(api.calls.isEmpty)

    // First sign-in attempt gets 500, so registeredToken stays nil.
    await push.didSignIn()
    #expect(push.registeredToken == nil)
    #expect(api.inputs == ["registerDevice \(sampleTokenHex) sandbox"])

    // Next foreground refresh retries and succeeds.
    await push.registerIfAuthorized()
    #expect(push.registeredToken == sampleTokenHex)
    #expect(api.inputs == [
        "registerDevice \(sampleTokenHex) sandbox",
        "registerDevice \(sampleTokenHex) sandbox",
    ])
}

@MainActor
@Test
func unregisterDeletesTokenAndNextSignInReRegistersIt() async {
    let api = FakeAPI(.init(
        registerDevice: [.noContent(.init()), .noContent(.init())],
        deleteDevice: [.noContent(.init())]
    ))
    let notifications = FakeNotifications(status: .authorized)
    let registrar = FakeRegistrar()
    let push = PushRegistration(api: api, notifications: notifications, registrar: registrar, environment: .sandbox)

    await push.didSignIn()
    await push.didRegister(deviceToken: sampleTokenData)
    await push.unregister()

    #expect(push.registeredToken == nil)
    #expect(push.deviceToken == sampleTokenHex)
    #expect(api.inputs == [
        "registerDevice \(sampleTokenHex) sandbox",
        "deleteDevice \(sampleTokenHex)",
    ])

    // Signing into another account on the same physical device re-registers the cached token.
    await push.didSignIn()
    #expect(push.registeredToken == sampleTokenHex)
    #expect(api.inputs == [
        "registerDevice \(sampleTokenHex) sandbox",
        "deleteDevice \(sampleTokenHex)",
        "registerDevice \(sampleTokenHex) sandbox",
    ])
}

@MainActor
@Test
func didSignOutClearsRegisteredStateWithoutApiCall() async {
    let api = FakeAPI(.init(
        registerDevice: [.noContent(.init()), .noContent(.init())]
    ))
    let notifications = FakeNotifications(status: .authorized)
    let registrar = FakeRegistrar()
    let push = PushRegistration(api: api, notifications: notifications, registrar: registrar, environment: .sandbox)

    await push.didSignIn()
    await push.didRegister(deviceToken: sampleTokenData)
    push.didSignOut()
    #expect(push.registeredToken == nil)
    #expect(api.calls == ["registerDevice"])

    await push.didSignIn()
    #expect(api.calls == ["registerDevice", "registerDevice"])
}

@MainActor
@Test
func raceTabPermissionPromptTriggersRemoteRegistration() async throws {
    let api = FakeAPI(.init(getMe: [.ok(.init(body: .json(grouped)))]))
    let profile = Profile(api: api)
    try await profile.load()
    let notifications = FakeNotifications(status: .notDetermined, grant: true)
    let registrar = FakeRegistrar()
    let push = PushRegistration(api: api, notifications: notifications, registrar: registrar, environment: .sandbox)
    let races = Races(
        api: api,
        profile: profile,
        reminder: Reminder(center: notifications, profile: profile),
        notifications: notifications,
        onNotificationsAuthorized: { await push.registerIfAuthorized() }
    )

    await push.didSignIn()
    await races.requestNotificationsIfNeeded()
    #expect(registrar.calls == 1)
}

@MainActor
@Test(.timeLimit(.minutes(1)))
func staleRegistrationAcrossSignOutAndSignInDoesNotMarkNewSessionRegistered() async {
    let (entered, markEntered) = AsyncStream.makeStream(of: Void.self)
    let (release, markRelease) = AsyncStream.makeStream(of: Void.self)
    let api = FakeAPI(
        .init(registerDevice: [.noContent(.init()), .noContent(.init())]),
        holdRegisterDevice: { call in
            guard call == 1 else { return }
            markEntered.yield()
            markEntered.finish()
            for await _ in release { break }
        }
    )
    let notifications = FakeNotifications(status: .authorized)
    let registrar = FakeRegistrar()
    let push = PushRegistration(api: api, notifications: notifications, registrar: registrar, environment: .sandbox)

    await push.didSignIn()
    let staleUpload = Task { await push.didRegister(deviceToken: sampleTokenData) }
    for await _ in entered { break }

    push.didSignOut()
    let newSignIn = Task { await push.didSignIn() }
    markRelease.yield()
    markRelease.finish()
    await staleUpload.value
    await newSignIn.value

    #expect(api.calls == ["registerDevice", "registerDevice"])
    #expect(push.registeredToken == sampleTokenHex)
}
