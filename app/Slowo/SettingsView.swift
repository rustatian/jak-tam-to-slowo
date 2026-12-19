import SwiftUI

struct SettingsView: View {
    let profile: Profile
    let session: Session
    let reminder: Reminder
    let push: PushRegistration
    let progress: LearningProgress

    @State private var pendingDirection: Components.Schemas.Direction?
    @State private var pendingReminder: Bool?
    @State private var directionToken = 0
    @State private var reminderToken = 0
    @State private var loggingOut = false
    @State private var error: String?
    @State private var givingConsent = false
    @State private var confirmWithdraw = false
    @State private var confirmLogOut = false
    @State private var confirmDeleteAccount = false
    @State private var deletingAccount = false
    @Environment(\.scenePhase) private var scenePhase

    var body: some View {
        @Bindable var progress = progress
        ThemedForm {
            if let me = profile.me {
                Section("Postęp") {
                    ProgressSummaryCard(progress: progress)
                    Picker("Cel dzienny", selection: $progress.dailyGoal) {
                        ForEach(LearningProgress.goalPresets, id: \.self) { count in
                            Text("\(count) fiszek").tag(count)
                        }
                    }
                    BadgesShelfView(progress: progress, compact: true)
                }
                Section("Profil") {
                    NavigationLink {
                        NameView(title: "Nazwa w grupie", name: me.displayName) { try await profile.update(.init(displayName: $0)) }
                    } label: {
                        LabeledContent("Nazwa w grupie", value: me.displayName.isEmpty ? "Brak" : me.displayName)
                    }
                    Picker("Kierunek nauki", selection: direction(me)) {
                        Text("Z rosyjskiego na polski").tag(Components.Schemas.Direction.ruPl)
                        Text("Z polskiego na rosyjski").tag(Components.Schemas.Direction.plRu)
                    }
                    Toggle("Przypomnienie o powtórkach", isOn: reminderBinding)
                }
                Section("AI") {
                    LabeledContent("Zgoda na AI", value: me.aiConsentAt.map { "od " + polishDate($0) } ?? "brak")
                    if me.aiConsentAt == nil {
                        Button("Udziel zgody") { givingConsent = true }
                    } else {
                        Button("Wycofaj zgodę", role: .destructive) { confirmWithdraw = true }
                            .confirmationDialog("Wycofać zgodę na AI?", isPresented: $confirmWithdraw, titleVisibility: .visible) {
                                Button("Wycofaj", role: .destructive) {
                                    save { try await profile.withdrawConsent() }
                                }
                            }
                    }
                }
                Section("Konto") {
                    LabeledContent("E-mail", value: me.email)
                    NavigationLink("Zmień hasło") {
                        ChangePasswordView(session: session)
                    }
                    Button("Wyloguj się", role: .destructive) { confirmLogOut = true }
                        .disabled(loggingOut)
                        .confirmationDialog("Wylogować się?", isPresented: $confirmLogOut, titleVisibility: .visible) {
                            Button("Wyloguj się", role: .destructive) {
                                guard !loggingOut else { return }
                                loggingOut = true
                                Task {
                                    defer { loggingOut = false }
                                    await push.unregister()
                                    await session.logOut()
                                }
                            }
                        }
                    Button("Usuń konto", role: .destructive) { confirmDeleteAccount = true }
                        .confirmationDialog("Usunąć konto?", isPresented: $confirmDeleteAccount, titleVisibility: .visible) {
                            Button("Usuń konto", role: .destructive) {
                                deleteAccount()
                            }
                        } message: {
                            Text("Usuniemy Twoje konto i postępy w nauce. Jeśli jesteś ostatnią osobą w grupie, usuniemy też grupę i jej fiszki. Tej operacji nie można cofnąć.")
                        }
                }
                if let error {
                    Section {
                        Text(error).foregroundStyle(.red)
                    }
                }
            }
        }
        .disabled(deletingAccount)
        .navigationBarBackButtonHidden(deletingAccount)
        // SwiftUI runs this task again when a sign-out removes the views. A refresh then adds the removed notification again.
        .task {
            if session.isSignedIn {
                await reminder.refresh()
            }
        }
        .onChange(of: scenePhase) { _, phase in
            // Notification permission can change in iOS Settings while the app is in the background.
            if phase == .active, session.isSignedIn {
                Task { await reminder.refresh() }
            }
        }
        .navigationTitle("Ustawienia")
        .sheet(isPresented: $givingConsent) {
            ConsentView(profile: profile)
        }
    }

    /// Shows the chosen value at once; after a failure it shows the stored value again.
    private func direction(_ me: Components.Schemas.Me) -> Binding<Components.Schemas.Direction> {
        Binding {
            pendingDirection ?? me.direction
        } set: { value in
            pendingDirection = value
            directionToken &+= 1
            let token = directionToken
            save(isCurrent: { directionToken == token }, then: {
                if directionToken == token {
                    pendingDirection = nil
                }
            }) { try await profile.update(.init(direction: value)) }
        }
    }

    private var reminderBinding: Binding<Bool> {
        Binding {
            pendingReminder ?? reminder.isOn
        } set: { value in
            pendingReminder = value
            reminderToken &+= 1
            let token = reminderToken
            save(isCurrent: { reminderToken == token }, then: {
                if reminderToken == token {
                    pendingReminder = nil
                }
            }) {
                if value {
                    try await reminder.turnOn()
                    await push.registerIfAuthorized()
                } else {
                    try await reminder.turnOff()
                }
            }
        }
    }

    private func deleteAccount() {
        guard !deletingAccount else { return }
        deletingAccount = true
        error = nil
        Task {
            defer { deletingAccount = false }
            do {
                try await profile.deleteAccount()
                session.signOut()
            } catch {
                self.error = errorMessage(error)
            }
        }
    }

    private func save(
        isCurrent: @escaping () -> Bool = { true },
        then done: @escaping () -> Void = {},
        _ action: @escaping () async throws -> Void
    ) {
        Task {
            do {
                try await action()
                if isCurrent() {
                    error = nil
                }
            } catch {
                if isCurrent() {
                    self.error = errorMessage(error)
                }
            }
            done()
        }
    }
}

/// The interface is Polish only, and `Locale.current` follows the language of the device.
func polishDate(_ date: Date) -> String {
    date.formatted(.dateTime.day().month(.wide).year().locale(Locale(identifier: "pl_PL")))
}

struct NameView: View {
    let title: LocalizedStringKey
    let save: (String) async throws -> Void

    @State private var name: String
    @State private var working = false
    @State private var error: String?
    @Environment(\.dismiss) private var dismiss

    init(title: LocalizedStringKey, name: String, save: @escaping (String) async throws -> Void) {
        self.title = title
        self.save = save
        _name = State(initialValue: name)
    }

    var body: some View {
        ThemedForm {
            Section {
                TextField(title, text: $name)
                    .textInputAutocapitalization(.words)
            } footer: {
                VStack(alignment: .leading) {
                    Text("Od 1 do 40 znaków.")
                    if let error {
                        Text(error).foregroundStyle(.red)
                    }
                }
            }
        }
        .navigationTitle(title)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button("Zapisz") { Task { await submit() } }
                    .disabled(working || trimmedName(name) == nil)
            }
        }
    }

    private func submit() async {
        guard let valid = trimmedName(name) else { return }
        working = true
        defer { working = false }
        do {
            try await save(valid)
            dismiss()
        } catch {
            self.error = errorMessage(error)
        }
    }
}

struct ChangePasswordView: View {
    let session: Session

    @State private var currentPassword = ""
    @State private var newPassword = ""
    @State private var confirmPassword = ""
    @State private var working = false
    @State private var error: String?
    @Environment(\.dismiss) private var dismiss

    private var passwordsMismatch: Bool {
        !confirmPassword.isEmpty && confirmPassword != newPassword
    }

    private var canSubmit: Bool {
        !working
            && !currentPassword.isEmpty
            && currentPassword.unicodeScalars.count <= 128
            && (8...128).contains(newPassword.unicodeScalars.count)
            && confirmPassword == newPassword
    }

    var body: some View {
        ThemedForm {
            Section {
                SecureField("Obecne hasło", text: $currentPassword)
                    .textContentType(.password)
                SecureField("Nowe hasło", text: $newPassword)
                    .textContentType(.newPassword)
                SecureField("Powtórz nowe hasło", text: $confirmPassword)
                    .textContentType(.newPassword)
                    .onSubmit {
                        if canSubmit {
                            Task { await submit() }
                        }
                    }
            } footer: {
                VStack(alignment: .leading, spacing: 6) {
                    Text(passwordRules)
                    if passwordsMismatch {
                        Text("Hasła nie są takie same.").foregroundStyle(.red)
                    } else if let error {
                        Text(error).foregroundStyle(.red)
                    }
                }
            }
        }
        .navigationTitle("Zmień hasło")
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                Button("Zapisz") { Task { await submit() } }
                    .disabled(!canSubmit)
            }
        }
    }

    private func submit() async {
        guard canSubmit else { return }
        working = true
        error = nil
        defer { working = false }
        do {
            try await session.changePassword(currentPassword: currentPassword, newPassword: newPassword)
            dismiss()
        } catch {
            self.error = errorMessage(error)
        }
    }
}
