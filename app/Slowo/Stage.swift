import Foundation

/// The backend stack that the app talks to.
struct Stage: Sendable {
    let apiURL: URL

    /// The production stack, the only stack.
    static let current = Stage(
        apiURL: URL(string: "https://slowo-api-ufm46qaboa-ez.a.run.app")!
    )
}
