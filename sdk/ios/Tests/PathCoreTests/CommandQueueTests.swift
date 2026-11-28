import Foundation
import Testing

@testable import PathCore

/// The caller-side cap on calls waiting for the SDK queue.
struct CommandQueueTests {
  @Test func dropsAndCountsCallsBeyondTheCapsButNeverConsentOrReset() throws {
    let harness = EngineHarness()
    harness.setUp()
    let anonymousID = harness.engine.inspect { $0.state.anonymousID }
    let gate = DispatchSemaphore(value: 0)
    harness.engine.queue.async { gate.wait() }

    for index in 0..<(Engine.maxPendingCommands + 100) {
      harness.engine.submit(.track("E\(index)", properties: [:]))
    }
    for index in 0..<(Engine.maxPendingCommands + 50) {
      harness.engine.submit(.register(["k": "\(index)"]))
    }
    harness.engine.submit(.reset)
    harness.engine.submit(.optIn)
    #expect(harness.engine.droppedCallCount == 150)
    gate.signal()

    #expect(harness.pendingCount() == Engine.maxPendingCommands)
    let state = harness.engine.inspect { $0.state }
    #expect(state.anonymousID != anonymousID)
    #expect(state.superProperties.isEmpty && state.isOptedIn)

    // Capacity is returned once the queue drains.
    harness.engine.submit(.track("After", properties: [:]))
    #expect(harness.pendingCount() == Engine.maxPendingCommands + 1)
    #expect(harness.engine.droppedCallCount == 150)
  }
}
