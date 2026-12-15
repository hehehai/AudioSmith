import Foundation

// music.generate (docs/protocol-v2.md §5.7): text/lyrics → 48 kHz stereo music.
// The Swift mirror of internal/engine/proto/music.go. Optional here = omitempty there.

extension Method {
    public static let musicGenerate = "music.generate"
    /// Notification: one streamed audio window is ready.
    public static let musicChunk = "music.chunk"
}

public struct MusicGenerateParams: Codable, Sendable {
    public var model: String
    public var modelPath: String?
    public var prompt: String
    public var lyrics: String?
    public var instrumental: Bool?
    public var language: String?
    public var duration: Double?
    public var bpm: Int?
    public var key: String?
    public var timeSignature: String?
    public var seed: Int64?
    public var steps: Int?
    public var guidance: Double?
    public var scoreABC: String?
    public var stream: Bool?
    public var outPath: String

    public init(model: String, prompt: String, outPath: String) {
        self.model = model
        self.prompt = prompt
        self.outPath = outPath
    }
}

public struct MusicGenerateResult: Codable, Sendable {
    public var outPath: String
    public var sampleRate: Int
    public var channels: Int
    public var duration: Double
    public var seed: Int64?
    public var bpm: Int?
    public var key: String?
    public var scoreABC: String?
    public var genSeconds: Double

    public init(outPath: String, sampleRate: Int, channels: Int, duration: Double, genSeconds: Double) {
        self.outPath = outPath
        self.sampleRate = sampleRate
        self.channels = channels
        self.duration = duration
        self.genSeconds = genSeconds
    }
}

public struct MusicChunk: Codable, Sendable {
    public var job: String
    public var seq: Int
    public var sampleRate: Int
    public var channels: Int
    public var pcmPath: String?
    public var data: Data?
    public var final: Bool?

    public init(job: String, seq: Int, sampleRate: Int, channels: Int) {
        self.job = job
        self.seq = seq
        self.sampleRate = sampleRate
        self.channels = channels
    }
}
