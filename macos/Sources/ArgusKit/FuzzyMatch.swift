import Foundation

/// Subsequence matching for the command palette: every query character must appear in
/// order; consecutive runs and word starts score higher.
public enum FuzzyMatch {
    /// `nil` when `query` is not a subsequence of `candidate`. An empty query matches with 0.
    public static func score(_ query: String, in candidate: String) -> Int? {
        let needle = Array(query.lowercased().filter { !$0.isWhitespace })
        if needle.isEmpty { return 0 }
        let hay = Array(candidate.lowercased())
        var score = 0
        var hayIndex = 0
        var previousMatch = -2
        for ch in needle {
            var found = -1
            while hayIndex < hay.count {
                if hay[hayIndex] == ch {
                    found = hayIndex
                    hayIndex += 1
                    break
                }
                hayIndex += 1
            }
            if found < 0 { return nil }
            score += 1
            if found == previousMatch + 1 { score += 5 }
            if found == 0 || isBoundary(hay[found - 1]) { score += 8 }
            previousMatch = found
        }
        // Prefer tighter candidates when everything else ties.
        return score * 100 - min(hay.count, 99)
    }

    /// Items matching `query`, best first; ties keep their input order.
    public static func rank<T>(_ items: [T], query: String, key: (T) -> String) -> [T] {
        let scored = items.enumerated().compactMap { index, item -> (Int, Int, T)? in
            guard let s = score(query, in: key(item)) else { return nil }
            return (s, index, item)
        }
        return scored.sorted { $0.0 != $1.0 ? $0.0 > $1.0 : $0.1 < $1.1 }.map(\.2)
    }

    private static func isBoundary(_ ch: Character) -> Bool {
        ch == "-" || ch == "_" || ch == "/" || ch == " " || ch == "." || ch == ":"
    }
}
