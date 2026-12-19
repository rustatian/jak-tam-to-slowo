import Foundation
import Observation

enum ProfileError: Error, Equatable {
    /// The server rejected the request with this message.
    case rejected(String)
    case deleteFailed
    case unexpected
}

/// The trimmed name, or nil when it breaks the server's rule: 1 to 40 Unicode scalars after the trim, with no disallowed scalars.
/// The server counts code points, so `String.count` (grapheme clusters) would accept names that it rejects.
func trimmedName(_ input: String) -> String? {
    let name = trimmed(input)
    let scalars = name.unicodeScalars
    return (1...40).contains(scalars.count) && !scalars.contains(where: isDisallowedScalar) ? name : nil
}

/// The profile of the signed-in user, as the server has it.
@MainActor
@Observable
final class Profile {
    static let cacheKey = "slowo.profile.cachedMe"

    static func clearCache(defaults: UserDefaults = .standard) {
        defaults.removeObject(forKey: cacheKey)
    }

    private(set) var me: Components.Schemas.Me?

    private let api: any APIProtocol
    private let defaults: UserDefaults?
    private var loadGeneration = 0
    private var invalidated = false

    init(api: any APIProtocol, defaults: UserDefaults? = nil) {
        self.api = api
        self.defaults = defaults
        if let data = defaults?.data(forKey: Self.cacheKey),
           let cached = try? JSONDecoder().decode(Components.Schemas.Me.self, from: data) {
            me = cached
        }
    }

    func load() async throws {
        guard !invalidated else { return }
        loadGeneration &+= 1
        let gen = loadGeneration
        guard case let .ok(ok) = try await api.getMe(.init()) else {
            throw ProfileError.unexpected
        }
        let loaded = try ok.body.json
        guard !invalidated, loadGeneration == gen else { return }
        me = loaded
        cache(loaded)
    }

    func update(_ change: Components.Schemas.MeUpdate) async throws {
        guard !invalidated else { return }
        loadGeneration &+= 1
        let gen = loadGeneration
        switch try await api.updateMe(.init(body: .json(change))) {
        case let .ok(ok):
            let updated = try ok.body.json
            guard !invalidated, loadGeneration == gen else { return }
            me = updated
            cache(updated)
        case let .badRequest(bad):
            throw ProfileError.rejected(try bad.body.json.message)
        default:
            throw ProfileError.unexpected
        }
    }

    /// The server sets the consent time, so the profile loads again.
    func giveConsent() async throws {
        guard case .noContent = try await api.giveAiConsent(.init()) else {
            throw ProfileError.unexpected
        }
        try await load()
    }

    func withdrawConsent() async throws {
        guard case .noContent = try await api.withdrawAiConsent(.init()) else {
            throw ProfileError.unexpected
        }
        try await load()
    }

    func deleteAccount() async throws {
        guard case .noContent = try await api.deleteMe(.init()) else {
            throw ProfileError.deleteFailed
        }
        invalidate()
    }

    /// Invalidates any in-flight profile requests and clears the cached profile for sign-out or deletion.
    func invalidate() {
        invalidated = true
        loadGeneration &+= 1
        me = nil
        if let defaults {
            Self.clearCache(defaults: defaults)
        }
    }

    private func cache(_ value: Components.Schemas.Me) {
        guard !invalidated, let defaults, let data = try? JSONEncoder().encode(value) else { return }
        defaults.set(data, forKey: Self.cacheKey)
    }
}
