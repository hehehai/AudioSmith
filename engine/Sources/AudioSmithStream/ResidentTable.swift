import AudioSmithProtocol
import Foundation

/// Pure resident-model table without MLX, so AudioSmithEngineTests can
/// exercise acquire, release, deferred unload and eviction directly.
public struct ResidentTable {
    public struct Entry {
        public var model: Any
        public var task: String
        public var sampleRate: Int
        public var bytes: Int64
        public var lastUsed: Date
        public var inUse: Int
        public var pendingUnload: Bool

        public init(model: Any, task: String, sampleRate: Int, bytes: Int64,
                    lastUsed: Date = Date(), inUse: Int = 1, pendingUnload: Bool = false) {
            self.model = model
            self.task = task
            self.sampleRate = sampleRate
            self.bytes = bytes
            self.lastUsed = lastUsed
            self.inUse = inUse
            self.pendingUnload = pendingUnload
        }
    }

    public private(set) var entries: [String: Entry] = [:]

    public init() {}

    public func loaded(now: Date = Date()) -> [LoadedModel] {
        entries.sorted { $0.value.lastUsed > $1.value.lastUsed }.map { id, r in
            LoadedModel(model: id, task: r.task, sampleRate: r.sampleRate, bytes: r.bytes,
                        idleSeconds: r.inUse > 0 ? 0 : max(now.timeIntervalSince(r.lastUsed), 0.001))
        }
    }

    public mutating func take(_ model: String, now: Date = Date()) -> Entry? {
        guard var r = entries[model] else { return nil }
        r.inUse += 1
        r.lastUsed = now
        entries[model] = r
        return r
    }

    /// Inserts a freshly loaded model and returns any idle LRU models evicted
    /// to keep counted models within maxResident.
    @discardableResult
    public mutating func insert(_ model: String, _ entry: Entry, maxResident: Int, smallModelBytes: Int64) -> [String] {
        entries[model] = entry
        let counted = { (r: Entry) in maxResident <= 1 || r.bytes >= smallModelBytes }
        var evicted: [String] = []
        while entries.values.filter(counted).count > maxResident,
              let lru = entries.filter({ $0.value.inUse == 0 && counted($0.value) }).min(by: { $0.value.lastUsed < $1.value.lastUsed })?.key {
            entries[lru] = nil
            evicted.append(lru)
        }
        return evicted
    }

    /// Drops matching idle models and returns their ids. Matching models with
    /// inUse > 0 stay resident: when idleAtLeast is nil or <= 0 they are marked
    /// pendingUnload so release() removes them once their last active job ends.
    public mutating func unload(_ model: String?, idleAtLeast: Double? = nil, now: Date = Date()) -> [String] {
        let hasIdleLimit = (idleAtLeast ?? 0) > 0
        var dropped: [String] = []
        for id in entries.keys.sorted() {
            guard model == nil || model == "" || id == model else { continue }
            guard var r = entries[id] else { continue }
            if r.inUse > 0 {
                if !hasIdleLimit {
                    r.pendingUnload = true
                    entries[id] = r
                }
                continue
            }
            if let idle = idleAtLeast, idle > 0, now.timeIntervalSince(r.lastUsed) < idle {
                continue
            }
            entries[id] = nil
            dropped.append(id)
        }
        return dropped
    }

    /// Releases one active use of model. Returns true when a pending unload
    /// removed the model upon reaching inUse == 0 (caller should clear MLX cache).
    @discardableResult
    public mutating func release(_ model: String, now: Date = Date()) -> Bool {
        guard var r = entries[model] else { return false }
        r.inUse = max(r.inUse - 1, 0)
        if r.inUse == 0 && r.pendingUnload {
            entries[model] = nil
            return true
        }
        r.lastUsed = now
        entries[model] = r
        return false
    }

    /// Evicts one idle LRU victim, preferring models that are not held.
    public mutating func evictLRU(isHeld: (String) -> Bool) -> String? {
        let idle = entries.filter { $0.value.inUse == 0 }
        let unheld = idle.filter { !isHeld($0.key) }
        let pick = unheld.isEmpty ? idle : unheld
        guard let lru = pick.min(by: { $0.value.lastUsed < $1.value.lastUsed })?.key else { return nil }
        entries[lru] = nil
        return lru
    }

    /// Drops idle models allowed under pressure level and returns their ids.
    public mutating func relieve(_ level: MemoryPressure, isHeld: (String) -> Bool) -> [String] {
        guard level.unloadsIdle else { return [] }
        let ids = entries.filter { $0.value.inUse == 0 && (level == .critical || !isHeld($0.key)) }.keys.sorted()
        for id in ids { entries[id] = nil }
        return ids
    }
}
