import AudioSmithProtocol
import Foundation
import XCTest
@testable import AudioSmithStream

final class ResidentTableTests: XCTestCase {
    private func entry(inUse: Int = 1, lastUsed: Date = Date(timeIntervalSinceReferenceDate: 1_000),
                       bytes: Int64 = 1 << 30) -> ResidentTable.Entry {
        ResidentTable.Entry(model: "stub-model", task: "tts", sampleRate: 24_000,
                            bytes: bytes, lastUsed: lastUsed, inUse: inUse)
    }

    func testUnloadWhileInUseDefersUntilRelease() {
        let t0 = Date(timeIntervalSinceReferenceDate: 1_000)
        let t1 = t0.addingTimeInterval(5)
        let t2 = t0.addingTimeInterval(10)

        for idleAtLeast in [nil, 0.0, -5.0] as [Double?] {
            var table = ResidentTable()
            table.insert("org/tts", entry(inUse: 1, lastUsed: t0), maxResident: 6, smallModelBytes: 512 << 20)

            let dropped = table.unload("org/tts", idleAtLeast: idleAtLeast, now: t1)
            XCTAssertEqual(dropped, [])
            XCTAssertNotNil(table.entries["org/tts"])
            XCTAssertEqual(table.entries["org/tts"]?.pendingUnload, true)
            let loaded = table.loaded(now: t1)
            XCTAssertEqual(loaded.map(\.model), ["org/tts"])
            XCTAssertEqual(loaded.first?.idleSeconds, 0)

            let unloadedOnRelease = table.release("org/tts", now: t2)
            XCTAssertTrue(unloadedOnRelease)
            XCTAssertNil(table.entries["org/tts"])
            XCTAssertTrue(table.loaded(now: t2).isEmpty)
        }
    }

    func testUnloadWithNestedInUseWaitsForLastRelease() {
        let t0 = Date(timeIntervalSinceReferenceDate: 1_000)
        var table = ResidentTable()
        table.insert("org/tts", entry(inUse: 1, lastUsed: t0), maxResident: 6, smallModelBytes: 512 << 20)
        XCTAssertEqual(table.take("org/tts", now: t0.addingTimeInterval(1))?.inUse, 2)

        XCTAssertEqual(table.unload("org/tts", idleAtLeast: nil, now: t0.addingTimeInterval(2)), [])
        XCTAssertEqual(table.entries["org/tts"]?.inUse, 2)
        XCTAssertEqual(table.entries["org/tts"]?.pendingUnload, true)

        XCTAssertFalse(table.release("org/tts", now: t0.addingTimeInterval(3)))
        XCTAssertEqual(table.entries["org/tts"]?.inUse, 1)
        XCTAssertEqual(table.entries["org/tts"]?.pendingUnload, true)
        XCTAssertEqual(table.loaded(now: t0.addingTimeInterval(3)).first?.idleSeconds, 0)

        XCTAssertTrue(table.release("org/tts", now: t0.addingTimeInterval(4)))
        XCTAssertNil(table.entries["org/tts"])
    }

    func testUnloadAllDropsIdleAndDefersActive() {
        let t0 = Date(timeIntervalSinceReferenceDate: 1_000)
        let t1 = t0.addingTimeInterval(10)
        var table = ResidentTable()
        table.insert("org/idle", entry(inUse: 0, lastUsed: t0), maxResident: 6, smallModelBytes: 512 << 20)
        table.insert("org/active", entry(inUse: 1, lastUsed: t0), maxResident: 6, smallModelBytes: 512 << 20)

        let dropped = table.unload(nil, idleAtLeast: nil, now: t1)
        XCTAssertEqual(dropped, ["org/idle"])
        XCTAssertNil(table.entries["org/idle"])
        XCTAssertEqual(table.entries["org/active"]?.pendingUnload, true)
        XCTAssertEqual(table.loaded(now: t1).map(\.model), ["org/active"])

        XCTAssertTrue(table.release("org/active", now: t1.addingTimeInterval(1)))
        XCTAssertTrue(table.entries.isEmpty)
    }

    func testUnloadWithPositiveIdleAtLeastDoesNotDeferActive() {
        let t0 = Date(timeIntervalSinceReferenceDate: 1_000)
        let t1 = t0.addingTimeInterval(120)
        var table = ResidentTable()
        table.insert("org/tts", entry(inUse: 1, lastUsed: t0), maxResident: 6, smallModelBytes: 512 << 20)

        XCTAssertEqual(table.unload("org/tts", idleAtLeast: 60, now: t1), [])
        XCTAssertEqual(table.entries["org/tts"]?.pendingUnload, false)

        // Release returns model to idle; because the earlier idle-gated unload
        // did not mark it pendingUnload, it stays resident until truly idle for 60s.
        XCTAssertFalse(table.release("org/tts", now: t1))
        XCTAssertNotNil(table.entries["org/tts"])
        XCTAssertEqual(table.unload("org/tts", idleAtLeast: 60, now: t1.addingTimeInterval(30)), [])
        XCTAssertEqual(table.unload("org/tts", idleAtLeast: 60, now: t1.addingTimeInterval(60)), ["org/tts"])
        XCTAssertNil(table.entries["org/tts"])
    }

    func testTakeWhilePendingUnloadReusesResidentAndUnloadsWhenDrained() {
        let t0 = Date(timeIntervalSinceReferenceDate: 1_000)
        var table = ResidentTable()
        table.insert("org/tts", entry(inUse: 1, lastUsed: t0), maxResident: 6, smallModelBytes: 512 << 20)

        XCTAssertEqual(table.unload("", idleAtLeast: nil, now: t0.addingTimeInterval(1)), [])
        XCTAssertEqual(table.entries["org/tts"]?.pendingUnload, true)

        // Another caller requesting the same model while inUse > 0 reuses the
        // resident instance instead of loading a duplicate copy.
        let taken = table.take("org/tts", now: t0.addingTimeInterval(2))
        XCTAssertNotNil(taken)
        XCTAssertEqual(taken?.inUse, 2)

        XCTAssertFalse(table.release("org/tts", now: t0.addingTimeInterval(3)))
        XCTAssertNotNil(table.entries["org/tts"])
        XCTAssertTrue(table.release("org/tts", now: t0.addingTimeInterval(4)))
        XCTAssertNil(table.entries["org/tts"])
    }

    func testReleaseMissingOrIdleWithoutPendingDoesNotUnload() {
        let t0 = Date(timeIntervalSinceReferenceDate: 1_000)
        var table = ResidentTable()
        XCTAssertFalse(table.release("org/missing", now: t0))

        table.insert("org/idle", entry(inUse: 0, lastUsed: t0), maxResident: 6, smallModelBytes: 512 << 20)
        XCTAssertFalse(table.release("org/idle", now: t0.addingTimeInterval(1)))
        XCTAssertNotNil(table.entries["org/idle"])
    }
}
