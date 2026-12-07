import SwiftUI

/// The form to create a group when the user has no group, else the group and its members.
struct GroupView: View {
    let profile: Profile
    let membership: Membership

    @State private var failed = false
    @State private var error: String?
    @State private var confirmLeave = false
    @State private var working = false

    var body: some View {
        // The ZStack keeps one identity for all states, so a change of the state does not start the task again.
        ZStack { content }
            .groundBackground(mood: .group)
            .navigationTitle(profile.me?.groupId == nil ? "Grupa" : membership.group?.name ?? "Grupa")
            .task(id: profile.me?.groupId) { await load() }
    }

    @ViewBuilder private var content: some View {
        if profile.me?.groupId == nil {
            CreateGroupView(membership: membership)
        } else if let group = membership.group {
            ThemedList(mood: nil) {
                Section {
                    HeroBannerCard(
                        systemImage: "person.3.fill",
                        title: "\(group.name)",
                        subtitle: "\(memberCountText(membership.members.count))",
                        gradient: Theme.heroGradient,
                        edgeColor: Theme.accent
                    ) {
                        HStack(spacing: -8) {
                            ForEach(Array(membership.members.prefix(3)), id: \.id) { member in
                                AvatarBadge(name: member.displayName.isEmpty ? "?" : member.displayName, size: 30)
                                    .overlay { Circle().strokeBorder(.white, lineWidth: 1.5) }
                            }
                        }
                    }
                    .listRowInsets(EdgeInsets())
                    .listRowBackground(Color.clear)
                }
                Section {
                    NavigationLink {
                        NameView(title: "Nazwa grupy", name: group.name) { try await membership.rename($0) }
                    } label: {
                        LabeledContent("Nazwa grupy", value: group.name)
                    }
                }
                Section("Członkowie") {
                    ForEach(membership.members, id: \.id) { member in
                        MemberRow(member: member, isMe: member.id == profile.me?.id) {
                            change { try await membership.remove(member.id) }
                        }
                    }
                }
                Section {
                    Button("Opuść grupę", role: .destructive) { confirmLeave = true }
                        .confirmationDialog("Opuścić grupę?", isPresented: $confirmLeave, titleVisibility: .visible) {
                            Button("Opuść grupę", role: .destructive) {
                                change { try await membership.leave() }
                            }
                        } message: {
                            if membership.members.count == 1 {
                                Text("Jesteś jedyną osobą w grupie, więc grupa zostanie usunięta razem ze słówkami.")
                            }
                        }
                } footer: {
                    if let error {
                        Text(error).foregroundStyle(.red)
                    }
                }
            }
            .refreshable { await load() }
        } else if failed {
            ContentUnavailableView {
                Label("Nie udało się połączyć z serwerem.", systemImage: "wifi.exclamationmark")
            } actions: {
                Button { Task { await load() } } label: {
                    Label("Spróbuj ponownie", systemImage: "arrow.clockwise")
                }
                .buttonStyle(SecondaryButtonStyle(tint: Theme.accent, fullWidth: false))
            }
        } else {
            ProgressView()
        }
    }

    private func load() async {
        failed = false
        do {
            try await membership.load()
            error = nil
        } catch {
            // The view went away or the group ID changed: the load did not fail.
            guard !Task.isCancelled else { return }
            if membership.group == nil {
                failed = true
            } else {
                self.error = errorMessage(error)
            }
        }
    }

    private func change(_ action: @escaping () async throws -> Void) {
        guard !working else { return }
        working = true
        Task {
            defer { working = false }
            do {
                try await action()
                error = nil
            } catch {
                self.error = errorMessage(error)
            }
        }
    }

    private func memberCountText(_ count: Int) -> String {
        if count == 1 {
            return "1 osoba w grupie"
        }
        let mod10 = count % 10
        let mod100 = count % 100
        if (2...4).contains(mod10) && !(12...14).contains(mod100) {
            return "\(count) osoby w grupie"
        }
        return "\(count) osób w grupie"
    }
}

private struct CreateGroupView: View {
    let membership: Membership

    @State private var name = ""
    @State private var working = false
    @State private var error: String?

    var body: some View {
        ThemedForm(mood: nil) {
            Section {
                TextField("Nazwa grupy", text: $name)
                    .textInputAutocapitalization(.words)
            } header: {
                Text("Nie należysz do żadnej grupy.")
            } footer: {
                VStack(alignment: .leading) {
                    Text("Od 1 do 40 znaków.")
                    if let error {
                        Text(error).foregroundStyle(.red)
                    }
                }
            }
            Section {
                Button { Task { await create() } } label: {
                    Label("Załóż grupę", systemImage: "person.3.fill")
                }
                .disabled(working || trimmedName(name) == nil)
                .primaryButtonRow()
            }
        }
    }

    private func create() async {
        guard let valid = trimmedName(name) else { return }
        working = true
        defer { working = false }
        do {
            try await membership.create(name: valid)
        } catch {
            self.error = errorMessage(error)
        }
    }
}

private struct MemberRow: View {
    let member: Components.Schemas.Member
    let isMe: Bool
    let remove: () -> Void

    @State private var confirmRemove = false

    var body: some View {
        let name = member.displayName.isEmpty ? "Bez nazwy" : member.displayName
        if isMe {
            LabeledContent {
                Text("Ty")
                    .font(.caption.bold())
                    .foregroundStyle(Theme.accent)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .background(Theme.accent.opacity(0.14), in: Capsule())
            } label: {
                label(name)
            }
        } else {
            label(name)
                // The swipe button has no role: a destructive role removes the row at once and closes the dialog on it.
                .swipeActions {
                    Button("Usuń") { confirmRemove = true }
                        .tint(.red)
                }
                .confirmationDialog("Usunąć osobę „\(name)” z grupy?", isPresented: $confirmRemove, titleVisibility: .visible) {
                    Button("Usuń", role: .destructive, action: remove)
                }
        }
    }

    /// The name after a colorful avatar badge with its first letter.
    private func label(_ name: String) -> some View {
        HStack(spacing: 12) {
            AvatarBadge(name: member.displayName.isEmpty ? "?" : member.displayName, size: 36)
            Text(name)
        }
    }
}
