import OpenAPIURLSession
import SwiftUI
import UIKit
import UserNotifications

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
    @Environment(\.scenePhase) private var scenePhase
    @State private var session: Session
    @State private var link: InvitationLink
    @State private var push: PushRegistration
    private let api: Client

    init() {
        let stage = Stage.current
        let session = Session(cognito: Cognito(url: stage.cognitoURL, clientID: stage.clientID), store: TokenStore())
        _session = State(initialValue: session)
        let api = Client(serverURL: stage.apiURL, configuration: .backend, transport: URLSessionTransport(), middlewares: [AuthMiddleware(session: session)])
        self.api = api
        _link = State(initialValue: InvitationLink(api: api))
        _push = State(initialValue: PushRegistration(api: api))
    }

    var body: some Scene {
        WindowGroup {
            // `onOpenURL` sits on one container of both branches, so it stays in place when the branch changes.
            ZStack {
                if session.isSignedIn {
                    // The sheets of the signed-in screens take the tint and the font from here.
                    SignedInView(api: api, session: session, link: link, push: push)
                        .tint(Theme.accent)
                        .fontDesign(.rounded)
                } else {
                    SignInView(session: session, link: link)
                }
            }
            .onAppear { appDelegate.connect(push) }
            .onOpenURL { link.open($0) }
            // Every sign-out path ends in `Session.signOut()`, so this removes the notification for all of them.
            .onChange(of: session.isSignedIn) { _, signedIn in
                if !signedIn {
                    push.didSignOut()
                    UNUserNotificationCenter.current().removePendingNotificationRequests(withIdentifiers: [Reminder.id])
                }
            }
            .onChange(of: scenePhase) { _, phase in
                if phase == .active, session.isSignedIn {
                    Task { await push.registerIfAuthorized() }
                }
            }
        }
    }
}

/// Loads the profile, which makes the user row on the first call, then shows the tabs.
/// After a sign-in without AI consent, it offers the consent screen once.
/// It shows one sheet at a time, and the invitation of a link goes first.
struct SignedInView: View {
    let session: Session
    let link: InvitationLink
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
    @State private var tab = AppTab.study

    private enum AppTab {
        case study, words, add, contests, group
    }

    init(api: Client, session: Session, link: InvitationLink, push: PushRegistration) {
        self.session = session
        self.link = link
        self.push = push
        let profile = Profile(api: api)
        _profile = State(initialValue: profile)
        _membership = State(initialValue: Membership(api: api, profile: profile))
        // The grammar check creates its cards through the object of the Słówka tab, so the list shows them with no pull.
        let cards = Cards(api: api, profile: profile)
        _cards = State(initialValue: cards)
        let reminder = Reminder(center: UNUserNotificationCenter.current(), profile: profile)
        _reminder = State(initialValue: reminder)
        _study = State(initialValue: Study(api: api, profile: profile, reminder: reminder))
        _draft = State(initialValue: CardDraft(api: api, profile: profile))
        _check = State(initialValue: GrammarCheck(api: api, profile: profile, collection: cards))
        _races = State(initialValue: Races(
            api: api,
            profile: profile,
            reminder: reminder,
            notifications: UNUserNotificationCenter.current(),
            onNotificationsAuthorized: { await push.registerIfAuthorized() }
        ))
    }

    var body: some View {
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
            // SwiftUI calls each setter with false also when the code closes the sheet.
            // The invitation setter forgets the token only while the model still shows the invitation.
            // The consent setter ends the offer only when no invitation takes the place of the consent sheet.
            .sheet(isPresented: Binding(get: { link.isPresented }, set: { if !$0 && link.isPresented { link.forget() } })) {
                InvitationView(link: link, profile: profile) { tab = .group }
            }
            .sheet(isPresented: Binding(get: { offeringConsent && !link.isPresented }, set: { if !$0 && !link.isPresented { offeringConsent = false } })) {
                ConsentView(profile: profile)
            }
        } else if failed {
            ContentUnavailableView {
                Label("Nie udało się połączyć z serwerem.", systemImage: "wifi.exclamationmark")
            } actions: {
                Button { failed = false } label: {
                    Label("Spróbuj ponownie", systemImage: "arrow.clockwise")
                }
                .buttonStyle(SecondaryButtonStyle(tint: Theme.accent, fullWidth: false))
            }
            .groundBackground(mood: .neutral)
        } else {
            ProgressView()
                .task { await load() }
                .groundBackground(mood: .neutral)
        }
    }

    private func load() async {
        do {
            try await profile.load()
            progress.bind(userId: profile.me?.id)
            offeringConsent = session.signedInThisRun && profile.me?.aiConsentAt == nil
            if link.token != nil {
                link.isPresented = true
            }
            Task { await push.didSignIn() }
        } catch {
            // After a 401 AuthMiddleware has signed out, and the sign-in screen replaces this view.
            failed = true
        }
    }
}
