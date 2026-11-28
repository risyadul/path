import Foundation

extension Engine {
  /// Requests a full drain and waits for it. For tests and background flushes.
  package func flushAndWait() async -> Bool {
    await withCheckedContinuation { continuation in
      queue.async {
        self.requestFlush { continuation.resume(returning: $0) }
      }
    }
  }

  /// Runs `body` on the SDK queue after every previously submitted command. Never call this
  /// from the main thread in production code.
  package func inspect<Value>(_ body: (Engine) throws -> Value) rethrows -> Value {
    try queue.sync { try body(self) }
  }
}
