import Foundation

/// Reuse the first non-empty chunk's storage: whole-take models have no
/// second chunk, so copying all those Float samples would be pure overhead.
public func appendMono(_ chunk: [Float], to samples: inout [Float]) {
    guard !chunk.isEmpty else { return }
    if samples.isEmpty {
        samples = chunk
    } else {
        samples.append(contentsOf: chunk)
    }
}

/// Little-endian 16-bit PCM for tts.chunk and WAV, or packed 24-bit WAV.
/// Fill one buffer instead of appending to Data per sample (per byte at 24 bits).
private func pack(_ samples: ArraySlice<Float>, bits: Int, into data: inout Data) {
    data.count = samples.count * (bits / 8)
    data.withUnsafeMutableBytes { (bytes: UnsafeMutableRawBufferPointer) in
        if bits == 16 {
            for (i, s) in samples.enumerated() {
                let v = Int16(max(-1, min(1, s)) * 32767)
                bytes[i * 2] = UInt8(truncatingIfNeeded: v)
                bytes[i * 2 + 1] = UInt8(truncatingIfNeeded: v >> 8)
            }
        } else {
            for (i, s) in samples.enumerated() {
                let v = Int32(max(-1, min(1, s)) * 8_388_607)
                bytes[i * 3] = UInt8(truncatingIfNeeded: v)
                bytes[i * 3 + 1] = UInt8(truncatingIfNeeded: v >> 8)
                bytes[i * 3 + 2] = UInt8(truncatingIfNeeded: v >> 16)
            }
        }
    }
}

public func pcm16(_ samples: ArraySlice<Float>) -> Data {
    var data = Data()
    pack(samples, bits: 16, into: &data)
    return data
}

/// Reuse one bounded scratch buffer per WAV writer, even when handed an
/// entire take. On macOS Float is already little-endian IEEE 754.
public struct PCMWriter: Sendable {
    private var scratch = Data()

    public init() {}

    public mutating func write(_ samples: ArraySlice<Float>, bits: Int, to file: FileHandle) throws {
        guard !samples.isEmpty else { return }
        if bits == 32 {
            try samples.withUnsafeBytes { try file.write(contentsOf: $0) }
            return
        }
        precondition(bits == 16 || bits == 24)
        var rest = samples
        while !rest.isEmpty {
            let part = rest.prefix(64 * 1024)
            pack(part, bits: bits, into: &scratch)
            try file.write(contentsOf: scratch)
            rest = rest.dropFirst(part.count)
        }
    }
}
