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
      #if targetEnvironment(simulator)
        if UIKitFixtures.hasApplication {
          // Inside the simulator host app the same pass measures about 0.9 ms before any
          // replay-specific check runs (render-server-backed views, Debug build), so it can
          // cross 1 ms; the hostless run and devices enforce the limit.
          withKnownIssue(
            "the hosted simulator run is near the 1 ms scan window", isIntermittent: true
          ) {
            #expect(p95 <= 1_000_000, "p95 \(p95) ns")
          }
          return
        }
      #endif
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
      UIKitFixtures.commit(window)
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
      #if targetEnvironment(simulator)
        // drawHierarchy has a fixed cost of about 19–28 ms on the simulator (PLAN, iOS replay);
        // the budget is checked on a device.
        withKnownIssue("drawHierarchy is far over budget on the simulator") {
          #expect(p95 <= ReplayRecorder.maxCaptureNanoseconds, "p95 \(p95) ns")
        }
      #else
        #expect(p95 <= ReplayRecorder.maxCaptureNanoseconds, "p95 \(p95) ns")
      #endif
      harness.drain()
      #expect(harness.stats.framesReceived >= 1)
    }

    private static func slowRecorder(_ harness: PipelineHarness) -> (ReplayRecorder, DrawCounter) {
      let counter = DrawCounter()
      let slow = FrameCapturer { window in
        counter.draws += 1
        guard let context = UIGraphicsGetCurrentContext() else { return false }
        window.layer.render(in: context)
        usleep(5_000)
        return true
      }
      let recorder = ReplayRecorder(
        pipeline: harness.pipeline, budget: MainThreadBudget(maxRollingPercent: 100),
        capturer: slow, notificationCenter: NotificationCenter())
      return (recorder, counter)
    }

    /// One capture over 4 ms is thrown away, never encoded, and stops replay for this app build
    /// (PLAN §3.2 rules 4 and 5, capture review decisions: skip, not degrade; no third stall).
    @Test func overBudgetCaptureIsDroppedAndStopsReplayForThisBuild() throws {
      let (window, _) = UIKitFixtures.window()
      let harness = Self.recordingHarness()
      let (recorder, counter) = Self.slowRecorder(harness)
      recorder.apply(harness.decision)

      #expect(recorder.capture(window) == .finished)
      harness.drain()
      #expect(recorder.counters.overBudget == 1)
      #expect(harness.stats.framesReceived == 0)
      #expect(harness.stats.disabledReason == "capture_over_budget")
      #expect(harness.decision == .off(.overBudget))

      // Nothing is drawn again in this process, whatever the pipeline says.
      recorder.capture(window)
      #expect(counter.draws == 1)
    }

    @Test func persistedDrawEstimateOverBudgetSkipsWithoutDrawing() throws {
      let (window, _) = UIKitFixtures.window()
      let harness = Self.recordingHarness()
      let (recorder, counter) = Self.slowRecorder(harness)
      var settings = try #require(harness.decision.settings)
      settings.drawEstimateNanoseconds = 5_000_000
      recorder.apply(.record(settings))

      #expect(recorder.capture(window) == .finished)
      harness.drain()
      #expect(counter.draws == 0)
      #expect(recorder.counters.overBudget == 1)
      #expect(harness.decision == .off(.overBudget))
    }

    @Test func drawCostIsReportedForTheNextLaunch() throws {
      let (window, _) = UIKitFixtures.window()
      let harness = Self.recordingHarness()
      let (recorder, counter) = Self.countingRecorder(harness)
      UIKitFixtures.warmUp(recorder, window)
      recorder.capture(window)
      harness.drain()
      harness.closeChunk()
      #expect(counter.draws == 2)  // the warm-up and the capture
      let relaunch = PipelineHarness(directory: harness.directory)
      #expect(relaunch.decision.settings?.drawEstimateNanoseconds != nil)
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
      UIKitFixtures.commit(window)

      let harness = PipelineHarness()
      harness.host.state.isUploadPaused = true
      harness.refresh()
      let (recorder, _) = UIKitFixtures.recorder(harness)
      // A cold capture can exceed 4 ms, which would stop replay by design.
      UIKitFixtures.warmUp(recorder, window)
      recorder.capture(window)
      harness.drain()
      harness.closeChunk()
      #expect(recorder.counters.overBudget == 0)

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

    // MARK: Moving screens

    private final class DrawCounter {
      var draws = 0
    }

    private static func countingRecorder(
      _ harness: PipelineHarness, center: NotificationCenter = NotificationCenter()
    ) -> (ReplayRecorder, DrawCounter) {
      let counter = DrawCounter()
      let capturer = FrameCapturer { window in
        counter.draws += 1
        guard let context = UIGraphicsGetCurrentContext() else { return false }
        window.layer.render(in: context)
        return true
      }
      let recorder = ReplayRecorder(
        pipeline: harness.pipeline, budget: MainThreadBudget(maxRollingPercent: 100),
        capturer: capturer, notificationCenter: center)
      return (recorder, counter)
    }

    private static func recordingHarness() -> PipelineHarness {
      let harness = PipelineHarness()
      harness.host.state.isUploadPaused = true
      harness.refresh()
      return harness
    }

    @Test func animatingScreenIsNotDrawn() {
      let (window, root) = UIKitFixtures.window()
      let sheet = UIView(frame: CGRect(x: 0, y: 452, width: 393, height: 400))
      sheet.addSubview(
        UIKitFixtures.label("Card 4111", frame: CGRect(x: 10, y: 10, width: 200, height: 20)))
      root.addSubview(sheet)
      let move = CABasicAnimation(keyPath: "position.y")
      move.fromValue = 1052
      move.toValue = 652
      move.duration = 30
      sheet.layer.add(move, forKey: "present")
      let harness = Self.recordingHarness()
      let (recorder, counter) = Self.countingRecorder(harness)

      #expect(recorder.capture(window) == .animating)
      harness.drain()
      #expect(counter.draws == 0)
      #expect(recorder.counters.skippedAnimating == 1)
      #expect(harness.stats.framesReceived == 0)

      sheet.layer.removeAllAnimations()
      UIKitFixtures.warmUp(recorder, window)
      #expect(recorder.capture(window) == .finished)
      harness.drain()
      #expect(counter.draws == 2)  // the warm-up and the capture
      #expect(harness.stats.framesReceived == 1)
    }

    @Test func keyboardAnimationSkipsCapture() {
      let (window, _) = UIKitFixtures.window()
      let harness = Self.recordingHarness()
      let center = NotificationCenter()
      let (recorder, counter) = Self.countingRecorder(harness, center: center)
      UIKitFixtures.warmUp(recorder, window)

      center.post(name: UIResponder.keyboardWillShowNotification, object: nil)
      #expect(recorder.capture(window) == .animating)
      center.post(name: UIResponder.keyboardDidShowNotification, object: nil)
      #expect(recorder.capture(window) == .finished)
      center.post(name: UIResponder.keyboardWillChangeFrameNotification, object: nil)
      #expect(recorder.capture(window) == .animating)
      center.post(name: UIResponder.keyboardDidChangeFrameNotification, object: nil)
      center.post(name: UIResponder.keyboardWillHideNotification, object: nil)
      #expect(recorder.capture(window) == .animating)
      center.post(name: UIResponder.keyboardDidHideNotification, object: nil)
      #expect(recorder.capture(window) == .finished)
      #expect(counter.draws == 3)  // the warm-up and two captures
    }

    @Test func keyboardWithoutADidNotificationStopsCountingAsAnimating() {
      var now: CFTimeInterval = 100
      let tracker = KeyboardAnimationTracker(now: { now })
      let center = NotificationCenter()
      tracker.start(center: center)
      center.post(name: UIResponder.keyboardWillShowNotification, object: nil)
      #expect(tracker.isAnimating)
      now += KeyboardAnimationTracker.maxAnimationDuration + 0.01
      #expect(!tracker.isAnimating)
    }

    @Test func navigationTransitionSkipsCapture() {
      let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 393, height: 852))
      let navigation = UINavigationController(rootViewController: UIViewController())
      window.rootViewController = navigation
      window.isHidden = false
      window.layoutIfNeeded()
      #expect(!ReplayRecorder.isTransitioning(window))
      let next = UIViewController()
      next.view.addSubview(
        UIKitFixtures.label("Balance", frame: CGRect(x: 10, y: 100, width: 200, height: 20)))
      navigation.pushViewController(next, animated: true)
      window.layoutIfNeeded()
      // Either the coordinator or the push's layer animations hold the capture back.
      let harness = Self.recordingHarness()
      let (recorder, counter) = Self.countingRecorder(harness)
      #expect(recorder.capture(window) == .animating)
      #expect(counter.draws == 0)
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
      #expect(PathSecureScreen.isSecure(window))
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
      #expect(!PathSecureScreen.isSecure(window))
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
