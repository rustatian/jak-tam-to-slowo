import SwiftUI

/// The invitation of the link that the app opened. A nil profile means that nobody is signed in.
struct InvitationView: View {
    let link: InvitationLink
    let profile: Profile?
    let accepted: () -> Void
    var signUp: () -> Void = {}

    @State private var loadError: (any Error)?
    @State private var groupName = ""
    @State private var displayName = ""
    @State private var working = false
    @State private var error: String?
    @State private var confirmLeave = false

    var body: some View {
        NavigationStack {
            content
                .groundBackground(mood: .group)
                .navigationTitle("Zaproszenie")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Zamknij") { link.forget() }
                    }
                }
        }
        .task(id: link.token) { await load() }
    }

    @ViewBuilder private var content: some View {
        if let preview = link.preview {
            ThemedForm(mood: .group) {
                Section {
                    line(preview)
                }
                if let profile {
                    acceptSections(profile, newGroup: preview.groupName == nil)
                } else {
                    Section {
                        Button { link.isPresented = false } label: {
                            Label("Zaloguj się", systemImage: "arrow.right.circle.fill")
                        }
                        .primaryButtonRow()
                    }
                    Section {
                        Button(action: signUp) {
                            Label("Załóż konto", systemImage: "person.badge.plus")
                        }
                        .secondaryButtonRow()
                    }
                }
            }
        } else if let loadError {
            ContentUnavailableView {
                Label(errorMessage(loadError), systemImage: "exclamationmark.triangle")
            } actions: {
                // A retry at once cannot help a dead invitation or the rate limit.
                switch loadError as? InvitationError {
                case .notFound, .tooManyTries:
                    EmptyView()
                default:
                    Button { Task { await load() } } label: {
                        Label("Spróbuj ponownie", systemImage: "arrow.clockwise")
                    }
                    .buttonStyle(SecondaryButtonStyle(tint: Theme.accent, fullWidth: false))
                }
            }
        } else {
            ProgressView()
        }
    }

    /// Verbatim text, so a name with Markdown characters shows as typed.
    private func line(_ preview: Components.Schemas.InvitationPreview) -> Text {
        guard let name = preview.groupName else {
            return Text("Masz zaproszenie do założenia nowej grupy.")
        }
        if let inviter = preview.invitedBy {
            return Text(verbatim: "\(inviter) zaprasza Cię do grupy „\(name)”.")
        }
        return Text(verbatim: "Masz zaproszenie do grupy „\(name)”.")
    }

    @ViewBuilder private func acceptSections(_ profile: Profile, newGroup: Bool) -> some View {
        let needsDisplayName = profile.me?.displayName.isEmpty == true
        if newGroup {
            Section {
                TextField("Nazwa grupy", text: $groupName)
                    .textInputAutocapitalization(.words)
            } footer: {
                Text("Od 1 do 40 znaków.")
            }
        }
        if needsDisplayName {
            Section {
                TextField("Twoja nazwa w grupie", text: $displayName)
                    .textInputAutocapitalization(.words)
            } footer: {
                Text("Od 1 do 40 znaków.")
            }
        }
        Section {
            Button {
                Task { await accept(profile, newGroup: newGroup) }
            } label: {
                Label(newGroup ? "Załóż grupę" : "Dołącz do grupy", systemImage: "person.3.fill")
            }
            .disabled(working || (newGroup && trimmedName(groupName) == nil) || (needsDisplayName && trimmedName(displayName) == nil))
            .primaryButtonRow()
            .confirmationDialog("Opuścić obecną grupę?", isPresented: $confirmLeave, titleVisibility: .visible) {
                Button(newGroup ? "Opuść i załóż grupę" : "Opuść i dołącz", role: .destructive) {
                    Task { await accept(profile, newGroup: newGroup, leaveGroup: true) }
                }
            } message: {
                if newGroup {
                    Text("Gdy założysz nową grupę, opuścisz obecną. Jeśli jesteś w niej jedyną osobą, grupa zostanie usunięta razem ze słówkami.")
                } else {
                    Text("Gdy dołączysz, opuścisz obecną grupę. Jeśli jesteś w niej jedyną osobą, grupa zostanie usunięta razem ze słówkami.")
                }
            }
        } footer: {
            if let error {
                Text(error).foregroundStyle(.red)
            }
        }
    }

    private func load() async {
        // forget() clears the token while the sheet closes: the closing sheet keeps its content.
        guard link.token != nil else { return }
        loadError = nil
        error = nil
        groupName = ""
        displayName = ""
        confirmLeave = false
        do {
            try await link.loadPreview()
        } catch {
            // The sheet closed or the token changed: the load did not fail.
            guard !Task.isCancelled else { return }
            loadError = error
        }
    }

    private func accept(_ profile: Profile, newGroup: Bool, leaveGroup: Bool = false) async {
        working = true
        defer { working = false }
        let name = profile.me?.displayName.isEmpty == true ? trimmedName(displayName) : nil
        do {
            try await link.accept(profile: profile, groupName: newGroup ? trimmedName(groupName) : nil, leaveGroup: leaveGroup)
            if let name {
                try? await profile.update(.init(displayName: name))
            }
            accepted()
        } catch InvitationError.inAnotherGroup {
            error = nil
            confirmLeave = true
        } catch {
            self.error = errorMessage(error)
        }
    }
}
