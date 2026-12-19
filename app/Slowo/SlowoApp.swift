import Foundation
import HTTPTypes
import OpenAPIRuntime
import OpenAPIURLSession
import SwiftUI
import UIKit
import UserNotifications

/// Routes long-running AI operations to a 300s URLSession while keeping normal API calls on shorter timeouts.
private struct TimeoutRoutingTransport: ClientTransport {
    let standard: URLSessionTransport
    let ai: URLSessionTransport

    private static let aiOperations: Set<String> = ["createDraft", "createGrammarCheck", "createReview"]

    func send(
        _ request: HTTPRequest,
        body: HTTPBody?,
        baseURL: URL,
        operationID: String
    ) async throws -> (HTTPResponse, HTTPBody?) {
        if Self.aiOperations.contains(operationID) {
            return try await ai.send(request, body: body, baseURL: baseURL, operationID: operationID)
        }
        return try await standard.send(request, body: body, baseURL: baseURL, operationID: operationID)
    }
}

/// Observes `scenePhase` outside `SlowoApp.body` so foreground transitions do not recreate `SignedInView`.
private struct ScenePhasePushModifier: ViewModifier {
    let session: Session
    let push: PushRegistration
    @Environment(\.scenePhase) private var scenePhase

    func body(content: Content) -> some View {
        content.onChange(of: scenePhase) { _, phase in
            if phase == .active, session.isSignedIn {
                Task { await push.registerIfAuthorized() }
            }
        }
    }
}

/// Receives APNs device tokens from iOS and presents race push notifications while the app is open.
@MainActor
final class AppDelegate: NSObject, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    private var push: PushRegistration?
    private var pendingToken: Data?

    func connect(_ push: PushRegistration) {
        self.push = push
        if let token = pendingToken {
            pendingToken = nil
            Task { await push.didRegister(deviceToken: token) }
        }
    }

    func application(
        _ application: UIApplication,
        didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil
    ) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        return true
    }

    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        if let push {
            Task { await push.didRegister(deviceToken: deviceToken) }
        } else {
            pendingToken = deviceToken
        }
    }

    func application(_ application: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: any Error) {
        // Simulator and offline launches cannot register with APNs; iOS retries on the next active launch.
    }

    nonisolated func userNotificationCenter(
        _ center: UNUserNotificationCenter,
        willPresent notification: UNNotification
    ) async -> UNNotificationPresentationOptions {
        [.banner, .sound]
    }
}

@main
struct SlowoApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @State private var session: Session
    @State private var push: PushRegistration
    private let api: Client

    init() {
        let stage = Stage.current
        let standardConfig = URLSessionConfiguration.default
        standardConfig.timeoutIntervalForRequest = 30
        standardConfig.timeoutIntervalForResource = 60
        let standardSession = URLSession(configuration: standardConfig)

        let aiConfig = URLSessionConfiguration.default
        aiConfig.timeoutIntervalForRequest = 300
        aiConfig.timeoutIntervalForResource = 300
        let aiSession = URLSession(configuration: aiConfig)

        let session = Session(
            auth: AuthClient(baseURL: stage.apiURL, send: { try await standardSession.data(for: $0) }),
            store: TokenStore()
        )
        if !session.isSignedIn {
            Profile.clearCache()
        }
        let api = Client(
            serverURL: stage.apiURL,
            configuration: .backend,
            transport: TimeoutRoutingTransport(
                standard: URLSessionTransport(configuration: .init(session: standardSession)),
                ai: URLSessionTransport(configuration: .init(session: aiSession))
            ),
            middlewares: [AuthMiddleware(session: session)]
        )
        self.api = api
        _session = State(initialValue: session)
        _push = State(initialValue: PushRegistration(api: api))
    }

    var body: some Scene {
        WindowGroup {
            ZStack {
                if session.isSignedIn {
                    // The sheets of the signed-in screens take the tint and the font from here.
                    SignedInView(api: api, session: session, push: push)
                        .tint(Theme.accent)
                        .fontDesign(.rounded)
                } else {
                    SignInView(session: session)
                }
            }
            .onAppear { appDelegate.connect(push) }
            // Every sign-out path ends in `Session.signOut()`, so this clears cached state for all of them.
            .onChange(of: session.isSignedIn) { _, signedIn in
                if !signedIn {
                    Profile.clearCache()
                    push.didSignOut()
                    UNUserNotificationCenter.current().removePendingNotificationRequests(withIdentifiers: [Reminder.id])
                }
            }
            .modifier(ScenePhasePushModifier(session: session, push: push))
        }
    }
}

/// Loads the profile, which makes the user row on the first call, then shows the tabs.
/// After a sign-in without AI consent, it offers the consent screen once.
struct SignedInView: View {
    let session: Session
    let push: PushRegistration

    @State private var profile: Profile
    @State private var membership: Membership
    @State private var cards: Cards
    @State private var study: Study
    @State private var reminder: Reminder
    @State private var draft: CardDraft
    @State private var check: GrammarCheck
    @State private var races: Races
    @State private var progress = LearningProgress()
    @State private var failed = false
    @State private var offeringConsent = false
    @State private var profileSynced = false
    @State private var pushStarted = false
    @State private var tab = AppTab.study
    @Environment(\.scenePhase) private var scenePhase

    private enum AppTab {
        case study, words, add, contests, group
    }

    init(api: Client, session: Session, push: PushRegistration) {
        self.session = session
        self.push = push
        let profile = Profile(api: api, defaults: .standard)
        _profile = State(initialValue: profile)
        _membership = State(initialValue: Membership(api: api, profile: profile))
        // The grammar check creates its cards through the object of the Słówka tab, so the list shows them with no pull.
        let cards = Cards(api: api, profile: profile)
        _cards = State(initialValue: cards)
        let reminder = Reminder(center: UNUserNotificationCenter.current(), profile: profile)
        _reminder = State(initialValue: reminder)
        _study = State(initialValue: Study(api: api, profile: profile, reminder: reminder))
        _draft = State(initialValue: CardDraft(api: api, profile: profile, collection: cards))
        _check = State(initialValue: GrammarCheck(api: api, profile: profile, collection: cards))
        _races = State(initialValue: Races(
            api: api,
            profile: profile,
            reminder: reminder,
            notifications: UNUserNotificationCenter.current(),
            onNotificationsAuthorized: { await push.registerIfAuthorized() }
        ))
        let progress = LearningProgress()
        if let userId = profile.me?.id {
            progress.bind(userId: userId)
        }
        _progress = State(initialValue: progress)
    }

    var body: some View {
        ZStack {
            if profile.me != nil {
                TabView(selection: $tab) {
                    Tab("Nauka", systemImage: "graduationcap", value: .study) {
                        NavigationStack {
                            StudyView(
                                profile: profile,
                                study: study,
                                progress: progress,
                                openRaces: { tab = .contests },
                                openAdd: { tab = .add }
                            )
                        }
                    }
                    Tab("Słówka", systemImage: "books.vertical", value: .words) {
                        NavigationStack {
                            WordsView(profile: profile, cards: cards)
                        }
                    }
                    Tab("Dodaj", systemImage: "plus.circle", value: .add) {
                        NavigationStack {
                            AddView(profile: profile, cards: cards, draft: draft, check: check) { offeringConsent = true }
                        }
                    }
                    Tab("Zawody", systemImage: "flag.checkered", value: .contests) {
                        NavigationStack {
                            RacesView(profile: profile, races: races, progress: progress)
                        }
                    }
                    Tab("Grupa", systemImage: "person.3", value: .group) {
                        NavigationStack {
                            GroupView(profile: profile, membership: membership)
                                .toolbar {
                                    ToolbarItem(placement: .topBarTrailing) {
                                        NavigationLink {
                                            SettingsView(
                                                profile: profile,
                                                session: session,
                                                reminder: reminder,
                                                push: push,
                                                progress: progress
                                            )
                                        } label: {
                                            Label("Ustawienia", systemImage: "gearshape")
                                        }
                                    }
                                }
                        }
                    }
                }
                // The keyboard covers the tab bar, so a drag on a screen hides the keyboard.
                .scrollDismissesKeyboard(.immediately)
                // A new group has its own due time. The next queue answer schedules the notification again.
                .onChange(of: profile.me?.groupId) { reminder.clear() }
                .onChange(of: profile.me?.id) { _, id in progress.bind(userId: id) }
                .sheet(isPresented: $offeringConsent) {
                    ConsentView(profile: profile)
                }
            } else if failed {
                ContentUnavailableView {
                    Label("Nie udało się połączyć z serwerem.", systemImage: "wifi.exclamationmark")
                } actions: {
                    Button {
                        failed = false
                        Task { await load() }
                    } label: {
                        Label("Spróbuj ponownie", systemImage: "arrow.clockwise")
                    }
                    .buttonStyle(SecondaryButtonStyle(tint: Theme.accent, fullWidth: false))
                }
                .groundBackground(mood: .neutral)
            } else {
                ProgressView()
                    .groundBackground(mood: .neutral)
            }
        }
        .task { await load() }
        .onChange(of: scenePhase) { _, phase in
            if phase == .active, session.isSignedIn, !profileSynced {
                Task { await load() }
            }
        }
        .onChange(of: session.isSignedIn) { _, signedIn in
            if !signedIn {
                profile.invalidate()
            }
        }
        .onDisappear {
            if !session.isSignedIn {
                profile.invalidate()
            }
        }
    }

    private func load() async {
        do {
            try await profile.load()
            profileSynced = true
            progress.bind(userId: profile.me?.id)
            offeringConsent = session.signedInThisRun && profile.me?.aiConsentAt == nil
        } catch {
            // After a 401 AuthMiddleware has signed out, and the sign-in screen replaces this view.
            if profile.me == nil {
                failed = true
            }
        }
        if session.isSignedIn, profile.me != nil, !pushStarted {
            pushStarted = true
            Task { await push.didSignIn() }
        }
    }
}
