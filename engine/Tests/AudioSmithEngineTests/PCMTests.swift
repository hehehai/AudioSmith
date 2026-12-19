import Foundation
import XCTest
@testable import AudioSmithStream

final class PCMTests: XCTestCase {
    // Original per-sample rules, including clipping and truncation (not
    // rounding) and preserving float bit patterns in 32-bit WAVs.
    private func reference(_ samples: ArraySlice<Float>, bits: Int) -> Data {
        var bytes = Data()
        for x in samples {
            let clipped = max(-1, min(1, x))
            switch bits {
            case 16:
                withUnsafeBytes(of: Int16(clipped * 32767).littleEndian) { bytes.append(contentsOf: $0) }
            case 24:
                withUnsafeBytes(of: Int32(clipped * 8_388_607).littleEndian) { bytes.append(contentsOf: $0.prefix(3)) }
            default:
                withUnsafeBytes(of: x.bitPattern.littleEndian) { bytes.append(contentsOf: $0) }
            }
        }
        return bytes
    }

    func testFirstChunkStorageAndLaterChunks() {
        let whole = (0 ..< 65_537).map { Float($0) * 0.5 }
        var take: [Float] = []
        appendMono([], to: &take)
        appendMono(whole, to: &take)
        whole.withUnsafeBufferPointer { original in
            take.withUnsafeBufferPointer { result in
                XCTAssertEqual(original.baseAddress, result.baseAddress)
            }
        }
        appendMono([], to: &take)
        whole.withUnsafeBufferPointer { original in
            take.withUnsafeBufferPointer { result in
                XCTAssertEqual(original.baseAddress, result.baseAddress)
            }
        }
        appendMono([-0.25, 0.25], to: &take)
        XCTAssertEqual(take, whole + [-0.25, 0.25])
    }

    func testChunkAndFileBytes() throws {
        let input: [Float] = [42, -.infinity, -2, -1, -0.5, -0.0, 0, 0.5, 1, 2, .infinity, .nan, 42]
        let edge = input.dropFirst().dropLast()
        let large = (0 ..< 131_083).map { Float($0 % 101) / 50 - 1 }
        let parts = [edge.prefix(0), edge.prefix(1), large.dropFirst(3), edge, edge.suffix(2)]
        for bits in [16, 24, 32] {
            let file = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
            try Data().write(to: file)
            defer { try? FileManager.default.removeItem(at: file) }
            let handle = try FileHandle(forWritingTo: file)
            var writer = PCMWriter()
            var expected = Data()
            for part in parts {
                let bytes = reference(part, bits: bits)
                if bits == 16 { XCTAssertEqual(pcm16(part), bytes) }
                expected.append(bytes)
                try writer.write(part, bits: bits, to: handle)
            }
            try handle.close()
            XCTAssertEqual(try Data(contentsOf: file), expected)
        }
    }
}
