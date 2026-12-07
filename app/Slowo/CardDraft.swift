import Foundation
import Observation

enum DraftError: Error, Equatable {
    /// The model refused to answer.
    case refused
    /// The model gave no card that the server accepts.
    case invalid
    case unavailable
    /// The server refused the text of the request.
    case badText
}

/// An AI draft of a translation card for the group of the signed-in user.
@MainActor
@Observable
final class CardDraft {
    enum Step: Equatable {
        case idle
        case waiting
        /// The text has more than one common meaning, and the learner picks one.
        case choices([String])
        case card(CardFields)
    }

    private(set) var step = Step.idle

    private let api: any APIProtocol
    private let profile: Profile

    init(api: any APIProtocol, profile: Profile) {
        self.api = api
        self.profile = profile
    }

    /// Asks for a draft of the text, with a meaning from the choices of an earlier draft of the same text.
    /// After an error the step is the step before the request.
    func request(text: String, kind: Components.Schemas.DraftKind = .translation, meaning: String? = nil) async throws {
        guard let groupId = profile.me?.groupId else { return }
        let before = step
        step = .waiting
        do {
            step = try await draft(groupId, kind, trimmed(text), meaning)
        } catch {
            step = before
            throw error
        }
    }

    func reset() {
        step = .idle
    }

    private func draft(_ groupId: String, _ kind: Components.Schemas.DraftKind, _ text: String, _ meaning: String?) async throws -> Step {
        let body = Components.Schemas.DraftCreate(text: text, meaningRu: meaning, kind: kind == .translation ? nil : kind)
        switch try await api.createDraft(.init(path: .init(groupId: groupId), body: .json(body))) {
        case let .ok(ok):
            let draft = try ok.body.json
            if let choices = draft.choices {
                return .choices(choices)
            }
            guard let card = draft.card else { throw DraftError.invalid }
            return .card(CardFields(card))
        case .badRequest:
            throw DraftError.badText
        case .forbidden:
            // The user lost the AI consent or the group. The profile loads again to show the current state.
            try await profile.load()
            return .idle
        case let .unprocessableContent(unprocessable):
            switch try unprocessable.body.json.error {
            case .refused:
                throw DraftError.refused
            case .invalid:
                throw DraftError.invalid
            }
        default:
            throw DraftError.unavailable
        }
    }
}
