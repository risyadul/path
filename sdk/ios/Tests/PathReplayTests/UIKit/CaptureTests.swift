#if canImport(UIKit)
  import ImageIO
  import PathAutocapture
  import PathCore
  import Testing
  import UIKit

  @testable import PathReplay

  @MainActor
  @Suite("Replay capture (UIKit)", .serialized)
  struct CaptureTests {
    private static func percentile(_ values: [UInt64], _ fraction: Double) -> UInt64 {
      let sorted = values.sorted()
      let index = min(sorted.count - 1, Int((Double(sorted.count) * fraction).rounded(.up)) - 1)
      return sorted[max(0, index)]
    }

    private static func now() -> UInt64 { DispatchTime.now().uptimeNanoseconds }

    /// The hierarchy pass is the main-thread work Path controls; the recorder leaves it at
    /// least 1 ms of the 4 ms capture budget (the rest is reserved for `drawHierarchy`).
    @Test func hierarchyPassOfAHeavyHierarchyFitsTheScanWindow() {
      let (window, root) = UIKitFixtures.window()
      let viewCount = UIKitFixtures.heavyHierarchy(rows: 48, in: root)
      #expect(viewCount >= 900)
      let scanner = HierarchyScanner(nowNanoseconds: Self.now)
      _ = scanner.scan(window)  // warm the class cache, as in a running app
      var timings: [UInt64] = []
      var masks = 0
      for _ in 0..<40 {
        let start = Self.now()
        let result = scanner.scan(window)
        timings.append(Self.now() - start)
        masks = result.masks.count
        #expect(!result.isAborted)
      }
      let p50 = Self.percentile(timings, 0.5)
      let p95 = Self.percentile(timings, 0.95)
      print(
        "PATH_REPLAY_SCAN_TIMING views=\(viewCount) masks=\(masks) passes=\(timings.count) "
          + "p50_us=\(p50 / 1000) p95_us=\(p95 / 1000) max_us=\((timings.max() ?? 0) / 1000)")
      #expect(p95 <= 1_000_000, "p95 \(p95) ns")
    }

    /// Needs a host app: without one `drawHierarchy` always fails (see `UIKitFixtures`).
    @Test(
      .enabled(
        if: UIKitFixtures.hasApplication,
        "drawHierarchy needs a host app; simctl spawn xctest has none"))
    func captureOfAHeavyHierarchyStaysWithinFourMilliseconds() throws {
      let (window, root) = UIKitFixtures.window()
      let viewCount = UIKitFixtures.heavyHierarchy(rows: 48, in: root)
      let harness = PipelineHarness()
      let (recorder, drawer) = UIKitFixtures.recorder(harness)
      // Warm the class cache and the renderer, as a running app would be.
      recorder.capture(window)
      for _ in 0..<40 { recorder.capture(window) }
      let timings = Array(recorder.recentCaptureNanoseconds.dropFirst())
      let p50 = Self.percentile(timings, 0.5)
      let p95 = Self.percentile(timings, 0.95)
      print(
        "PATH_REPLAY_TIMING drawer=\(drawer) views=\(viewCount) captures=\(timings.count) "
          + "p50_us=\(p50 / 1000) p95_us=\(p95 / 1000) max_us=\((timings.max() ?? 0) / 1000) "
          + "aborted=\(recorder.counters.aborted) draw_failures=\(recorder.counters.drawFailures)")
      #expect(recorder.counters.drawFailures == 0)
      #expect(recorder.counters.aborted == 0)
      #expect(p95 <= ReplayRecorder.maxCaptureNanoseconds, "p95 \(p95) ns")
      harness.drain()
      #expect(harness.stats.framesReceived >= 1)
    }

    /// A capture over 4 ms is thrown away, never encoded, and three of them stop replay for the
    /// session (PLAN §3.2 rules 4 and 5: skip, not degrade; self-disable on jank).
    @Test func overBudgetCapturesAreDroppedAndStopReplayForTheSession() {
      let (window, _) = UIKitFixtures.window()
      let harness = PipelineHarness()
      harness.host.state.isUploadPaused = true
      harness.refresh()
      let slow = FrameCapturer { window in
        guard let context = UIGraphicsGetCurrentContext() else { return false }
        window.layer.render(in: context)
        usleep(5_000)
        return true
      }
      let recorder = ReplayRecorder(
        pipeline: harness.pipeline, budget: MainThreadBudget(maxRollingPercent: 100),
        capturer: slow)
      for _ in 0..<ReplayRecorder.maxStrikes { recorder.capture(window) }
      harness.drain()

      #expect(recorder.counters.overBudget == ReplayRecorder.maxStrikes)
      #expect(harness.stats.framesReceived == 0)
      #expect(harness.stats.disabledReason == "capture_over_budget")
      #expect(harness.decision == .off(.disabledForSession))
    }

    @Test func maskedTextNeverReachesTheEncodedFrame() throws {
      let (window, root) = UIKitFixtures.window()
      root.backgroundColor = .white
      let secret = UILabel(frame: CGRect(x: 20, y: 200, width: 353, height: 120))
      secret.text = "SECRET"
      secret.font = .boldSystemFont(ofSize: 96)
      secret.textColor = .red
      secret.backgroundColor = .red
      root.addSubview(secret)
      let shown = UIView(frame: CGRect(x: 20, y: 500, width: 353, height: 120))
      shown.backgroundColor = .red
      root.addSubview(shown)
      window.layoutIfNeeded()

      let harness = PipelineHarness()
      harness.host.state.isUploadPaused = true
      harness.refresh()
      let (recorder, _) = UIKitFixtures.recorder(harness)
      // A cold first capture can exceed 4 ms and is then dropped by design; the second is warm.
      recorder.capture(window)
      recorder.capture(window)
      harness.drain()
      harness.closeChunk()
      #expect(recorder.counters.overBudget < 2)

      let chunk = try #require(try harness.decodedChunks().first)
      let frame = try #require(chunk.records.first { $0.kind == 2 })
      guard case .bytes(let jpeg) = frame.fields[1] else { throw MissingValue() }
      let scale = CGFloat(try #require(frame.fields[5]?.float))
      let image = try #require(
        CGImageSourceCreateWithData(Data(jpeg) as CFData, nil).flatMap {
          CGImageSourceCreateImageAtIndex($0, 0, nil)
        })
      #expect(CGFloat(image.width) == (393 * scale).rounded())
      let pixels = try RGBPixels(image)
      let maskPixel = pixels.at(x: Int(196 * scale), y: Int(260 * scale))
      let shownPixel = pixels.at(x: Int(196 * scale), y: Int(560 * scale))
      #expect(maskPixel.isGrey, "mask pixel \(maskPixel)")
      #expect(shownPixel.isRed, "unmasked pixel \(shownPixel)")
      // No red survives anywhere inside the label's rectangle.
      for y in stride(from: Int(205 * scale), to: Int(315 * scale), by: 3) {
        for x in stride(from: Int(25 * scale), to: Int(368 * scale), by: 3) {
          #expect(!pixels.at(x: x, y: y).isRed)
        }
      }
    }

    @Test func secureScreenIsNeverDrawn() throws {
      let (window, root) = UIKitFixtures.window()
      let secret = UILabel(frame: CGRect(x: 20, y: 200, width: 353, height: 120))
      secret.text = "SECRET"
      root.addSubview(secret)
      root.pathMasked = true
      window.layoutIfNeeded()

      let harness = PipelineHarness()
      harness.host.state.isUploadPaused = true
      harness.refresh()
      let (recorder, _) = UIKitFixtures.recorder(harness)
      #expect(ReplayRecorder.isSecureScreen(window))
      recorder.capture(window)
      harness.drain()
      harness.closeChunk()

      #expect(recorder.counters.securePlaceholders == 1)
      #expect(harness.stats.framesReceived == 0)
      let chunk = try #require(try harness.decodedChunks().first)
      let frame = try #require(chunk.records.first { $0.kind == 2 })
      #expect(frame.fields.isEmpty)
      #expect(chunk.records.contains { $0.kind == 6 })  // the viewport still describes the screen

      root.pathMasked = false
      #expect(!ReplayRecorder.isSecureScreen(window))
    }
  }

  struct RGBPixels {
    struct Pixel: CustomStringConvertible {
      var r: Int, g: Int, b: Int
      var isRed: Bool { r > 180 && g < 90 && b < 90 }
      var isGrey: Bool { abs(r - g) < 24 && abs(g - b) < 24 && r > 100 && r < 190 }
      var description: String { "rgb(\(r),\(g),\(b))" }
    }

    let width: Int
    let height: Int
    private let bytes: [UInt8]

    init(_ image: CGImage) throws {
      let width = image.width
      let height = image.height
      self.width = width
      self.height = height
      var buffer = [UInt8](repeating: 0, count: width * height * 4)
      let drawn = buffer.withUnsafeMutableBytes { raw -> Bool in
        guard
          let context = CGContext(
            data: raw.baseAddress, width: width, height: height, bitsPerComponent: 8,
            bytesPerRow: width * 4, space: CGColorSpace(name: CGColorSpace.sRGB)!,
            bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue)
        else { return false }
        context.draw(image, in: CGRect(x: 0, y: 0, width: width, height: height))
        return true
      }
      guard drawn else { throw MissingValue() }
      bytes = buffer
    }

    /// Top-left origin.
    func at(x: Int, y: Int) -> Pixel {
      let offset = (y * width + x) * 4
      return Pixel(r: Int(bytes[offset]), g: Int(bytes[offset + 1]), b: Int(bytes[offset + 2]))
    }
  }
#endif
