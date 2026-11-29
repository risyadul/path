#if canImport(UIKit) && !os(watchOS)
  import UIKit

  /// Draws a window into a downscaled bitmap on the main thread. Scale 1, at most 360 px wide.
  @MainActor
  final class FrameCapturer {
    static let maxWidthPx: CGFloat = 360

    /// Draws the window into the current UIKit graphics context, in points; false on failure.
    typealias Draw = @MainActor (UIWindow) -> Bool

    /// `drawHierarchy(in:afterScreenUpdates: false)`: the last frame the render server committed,
    /// without forcing a layout or render pass.
    static let drawHierarchy: Draw = { window in
      window.drawHierarchy(in: window.bounds, afterScreenUpdates: false)
    }

    /// Reused when the size matches and the pipeline has returned it.
    private var pooled: CapturedBitmap?
    private let drawWindow: Draw

    init(draw: @escaping Draw = FrameCapturer.drawHierarchy) {
      drawWindow = draw
    }

    struct Geometry: Equatable {
      var widthPx: Int
      var heightPx: Int
      /// Image pixels per point.
      var scale: CGFloat
    }

    static func geometry(for bounds: CGRect) -> Geometry? {
      guard bounds.width >= 1, bounds.height >= 1 else { return nil }
      let scale = min(1, maxWidthPx / bounds.width)
      return Geometry(
        widthPx: Int((bounds.width * scale).rounded()),
        heightPx: Int((bounds.height * scale).rounded()), scale: scale)
    }

    /// Returns nil when the window could not be drawn, for example when it is off screen.
    func draw(_ window: UIWindow, geometry: Geometry) -> CapturedBitmap? {
      let bitmap: CapturedBitmap
      if let pooled, pooled.widthPx == geometry.widthPx, pooled.heightPx == geometry.heightPx {
        bitmap = pooled
        self.pooled = nil
      } else {
        guard let created = CapturedBitmap(widthPx: geometry.widthPx, heightPx: geometry.heightPx)
        else { return nil }
        bitmap = created
        pooled = nil
      }
      let context = bitmap.context
      context.saveGState()
      context.setFillColor(UIColor.black.cgColor)
      context.fill(CGRect(x: 0, y: 0, width: geometry.widthPx, height: geometry.heightPx))
      // UIKit draws with a top-left origin in points.
      context.translateBy(x: 0, y: CGFloat(geometry.heightPx))
      context.scaleBy(x: geometry.scale, y: -geometry.scale)
      UIGraphicsPushContext(context)
      let isDrawn = drawWindow(window)
      UIGraphicsPopContext()
      context.restoreGState()
      return isDrawn ? bitmap : nil
    }

    /// Gives a bitmap back once the pipeline is done with it.
    func recycle(_ bitmap: CapturedBitmap) {
      pooled = bitmap
    }
  }
#endif
