import Foundation

extension ArgusClient {
    /// `GET /api/resident/timers` — the resident agent's active timers, soonest
    /// first. Read-only; any token. The REST surface has no timer writes.
    public func residentTimers() async throws -> [ResidentTimer] {
        struct Envelope: Decodable { let timers: [ResidentTimer]? }
        let env: Envelope = try await getDecoding("/api/resident/timers")
        return env.timers ?? []
    }
}
