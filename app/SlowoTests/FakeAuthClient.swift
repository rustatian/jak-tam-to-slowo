import Foundation
import Synchronization

@testable import Slowo

/// Answers the auth requests with a list of steps, and keeps the requests.
/// Request n gets step n, and the last step answers each later request.
final class FakeAuthClient: Sendable {
    struct Step: Sendable {
        var status = 200
        var answer = "{}"
        var failure: URLError?
    }

    private let steps: [Step]
    private let holdRequest: (@Sendable (_ call: Int) async -> Void)?
    private let sent = Mutex<[URLRequest]>([])

    init(steps: [Step], holdRequest: (@Sendable (_ call: Int) async -> Void)? = nil) {
        self.steps = steps
        self.holdRequest = holdRequest
    }

    init(
        status: Int = 200,
        answer: String = "{}",
        failure: URLError? = nil,
        holdRequest: (@Sendable (_ call: Int) async -> Void)? = nil
    ) {
        steps = [Step(status: status, answer: answer, failure: failure)]
        self.holdRequest = holdRequest
    }

    var requests: [URLRequest] { sent.withLock { $0 } }

    func send(_ request: URLRequest) async throws -> (Data, URLResponse) {
        let (call, step) = sent.withLock {
            $0.append(request)
            return ($0.count, steps[min($0.count, steps.count) - 1])
        }
        await holdRequest?(call)
        if let failure = step.failure {
            throw failure
        }
        let response = HTTPURLResponse(url: request.url!, statusCode: step.status, httpVersion: nil, headerFields: nil)!
        return (Data(step.answer.utf8), response)
    }

    func client(now: @escaping @Sendable () -> Date) -> AuthClient {
        AuthClient(baseURL: URL(string: "https://api.test")!, send: send, now: now)
    }
}

let start = try! Date("2026-11-11T10:00:00Z", strategy: .iso8601)
