import Foundation

/// Advisory or applied route. An observed model comes from the session rather
/// than from the route's intended provider/model.
public struct LaunchRoute: Decodable, Sendable, Equatable {
    public let state: String
    public let message: String?
    public let observedModel: String?

    private enum CodingKeys: String, CodingKey {
        case state, message
        case observedModel = "observed_model"
    }
}

public struct LaunchPolicyStatus: Decodable, Sendable, Identifiable {
    public var id: String { backend }
    public let backend: String
    public let message: String
    public let windows: [String]?
}

extension ArgusClient {
    public func launchPolicies() async throws -> [LaunchPolicyStatus] {
        struct Envelope: Decodable { let policies: [LaunchPolicyStatus] }
        let envelope: Envelope = try await getDecoding("/api/launch-routing/policies")
        return envelope.policies
    }
    public func launchPreview(project: String, backend: String, account: String) async throws -> LaunchRoute {
        let query = [URLQueryItem(name: "project", value: project), .init(name: "backend", value: backend), .init(name: "account", value: account)]
        return try await getDecoding("/api/launch-routing", query: query)
    }

    public func taskLaunchRoute(taskID: String) async throws -> LaunchRoute {
        try await getDecoding("/api/tasks/\(pc(taskID))/launch-route")
    }
}
