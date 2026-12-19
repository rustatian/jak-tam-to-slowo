import Observation

enum GroupError: Error, Equatable {
    /// The server rejected the group name.
    case badName
    case unexpected
}

/// The group of the signed-in user and its members, as the server has them.
@MainActor
@Observable
final class Membership {
    private(set) var group: Components.Schemas.Group?
    private(set) var members: [Components.Schemas.Member] = []

    private let api: any APIProtocol
    private let profile: Profile
    private var loadGeneration = 0
    private var mutationGeneration = 0

    init(api: any APIProtocol, profile: Profile) {
        self.api = api
        self.profile = profile
    }

    func load() async throws {
        // After a move to another group the old group does not show while the new one loads.
        if group?.id != profile.me?.groupId {
            clear()
        }
        guard let groupId = profile.me?.groupId else { return }
        loadGeneration &+= 1
        let loadGen = loadGeneration
        let mutGen = mutationGeneration
        async let groupTask = fetchGroup(groupId)
        async let membersTask = fetchMembers(groupId)
        let (groupResult, membersResult) = try await (groupTask, membersTask)
        guard profile.me?.groupId == groupId, loadGeneration == loadGen, mutationGeneration == mutGen else { return }
        switch (groupResult, membersResult) {
        case (.forbidden, _), (_, .forbidden):
            try await dropGroup()
        case let (.ok(group), .ok(members)):
            self.group = group
            self.members = members
        }
    }

    /// The view loads the new group when the group ID of the profile changes.
    func create(name: String) async throws {
        switch try await api.createGroup(.init(body: .json(.init(name: name)))) {
        // A conflict means that the user joined a group on another device.
        case .created, .conflict:
            try await profile.load()
        case .badRequest:
            throw GroupError.badName
        default:
            throw GroupError.unexpected
        }
    }

    func rename(_ name: String) async throws {
        guard let groupId = group?.id else { throw GroupError.unexpected }
        mutationGeneration &+= 1
        let mutGen = mutationGeneration
        let output = try await api.updateGroup(.init(path: .init(groupId: groupId), body: .json(.init(name: name))))
        guard group?.id == groupId, mutationGeneration == mutGen else { return }
        switch output {
        case let .ok(ok):
            group = try ok.body.json
        case .badRequest:
            throw GroupError.badName
        case .forbidden:
            try await dropGroup()
        default:
            throw GroupError.unexpected
        }
    }

    /// Removes another member. A member who is gone already is not an error.
    func remove(_ memberID: String) async throws {
        guard let groupId = group?.id else { throw GroupError.unexpected }
        mutationGeneration &+= 1
        let mutGen = mutationGeneration
        let output = try await api.removeGroupMember(.init(path: .init(groupId: groupId, userId: memberID)))
        guard group?.id == groupId, mutationGeneration == mutGen else { return }
        switch output {
        case .noContent, .notFound:
            switch try? await fetchMembers(groupId) {
            case let .ok(members):
                guard group?.id == groupId, mutationGeneration == mutGen else { return }
                self.members = members
            case .forbidden:
                guard group?.id == groupId, mutationGeneration == mutGen else { return }
                try? await dropGroup()
            case nil:
                break
            }
        case .forbidden:
            try await dropGroup()
        default:
            throw GroupError.unexpected
        }
    }

    func leave() async throws {
        guard let groupId = group?.id, let userId = profile.me?.id else { throw GroupError.unexpected }
        let output = try await api.removeGroupMember(.init(path: .init(groupId: groupId, userId: userId)))
        guard profile.me?.groupId == groupId else { return }
        switch output {
        // The user is not a member after each of these answers.
        case .noContent, .notFound, .forbidden:
            try await dropGroup()
        default:
            throw GroupError.unexpected
        }
    }

    private enum GroupResult: Sendable {
        case ok(Components.Schemas.Group)
        case forbidden
    }

    private enum MembersResult: Sendable {
        case ok([Components.Schemas.Member])
        case forbidden
    }

    private func fetchGroup(_ groupId: String) async throws -> GroupResult {
        switch try await api.getGroup(.init(path: .init(groupId: groupId))) {
        case let .ok(ok):
            return .ok(try ok.body.json)
        case .forbidden:
            return .forbidden
        default:
            throw GroupError.unexpected
        }
    }

    private func fetchMembers(_ groupId: String) async throws -> MembersResult {
        switch try await api.listGroupMembers(.init(path: .init(groupId: groupId))) {
        case let .ok(ok):
            return .ok(try ok.body.json.members)
        case .forbidden:
            return .forbidden
        default:
            throw GroupError.unexpected
        }
    }

    /// The user is not a member of the group. The profile loads again to get the current group ID.
    private func dropGroup() async throws {
        try await profile.load()
        clear()
    }

    private func clear() {
        loadGeneration &+= 1
        mutationGeneration &+= 1
        group = nil
        members = []
    }
}
