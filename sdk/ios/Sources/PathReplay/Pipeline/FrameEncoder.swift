import CoreGraphics
import Foundation
import ImageIO

/// A screenshot taken on the main thread, still unmasked. It never leaves this process: the
/// pipeline paints the masks into the same bitmap before anything is encoded.
final class CapturedBitmap: @unchecked Sendable {
  /// Owned exclusively by whoever holds this object: the main thread until it hands the bitmap
  /// to the pipeline, then the pipeline.
  let context: CGContext
  let widthPx: Int
  let heightPx: Int

  init?(widthPx: Int, heightPx: Int) {
    guard widthPx > 0, heightPx > 0,
      let space = CGColorSpace(name: CGColorSpace.sRGB),
      let context = CGContext(
        data: nil, width: widthPx, height: heightPx, bitsPerComponent: 8, bytesPerRow: 0,
        space: space,
        bitmapInfo: CGImageAlphaInfo.noneSkipFirst.rawValue
          | CGBitmapInfo.byteOrder32Little.rawValue)
    else { return nil }
    self.context = context
    self.widthPx = widthPx
    self.heightPx = heightPx
  }
}

/// A capture handed from the main thread to the pipeline.
struct CapturedFrame: Sendable {
  var bitmap: CapturedBitmap
  /// Rectangles to paint over, in bitmap pixels with a top-left origin.
  var masks: [CGRect]
  var timestampMs: Int64
  var viewport: ReplayViewport
  var pxPerPoint: Float
}

/// Paints masks, deduplicates and JPEG-encodes frames off the main thread.
enum FrameEncoder {
  /// Solid, opaque and independent of the content underneath, so masked text length and
  /// colour do not leak.
  static let maskColor = CGColor(srgbRed: 0.56, green: 0.56, blue: 0.58, alpha: 1)

  static func paintMasks(_ masks: [CGRect], into bitmap: CapturedBitmap) {
    let context = bitmap.context
    let height = CGFloat(bitmap.heightPx)
    context.saveGState()
    context.setFillColor(maskColor)
    for rect in masks {
      // CoreGraphics has a bottom-left origin.
      let flipped = CGRect(
        x: rect.minX, y: height - rect.maxY, width: rect.width, height: rect.height)
      context.fill(flipped.integral)
    }
    context.restoreGState()
  }

  /// 64-bit hash of every pixel, for skipping frames identical to the previous one.
  static func hash(_ bitmap: CapturedBitmap) -> UInt64? {
    let context = bitmap.context
    guard let data = context.data else { return nil }
    let count = context.bytesPerRow * context.height / MemoryLayout<UInt64>.size
    let words = data.bindMemory(to: UInt64.self, capacity: count)
    var hash: UInt64 = 0x9E37_79B9_7F4A_7C15
    for index in 0..<count {
      hash = (hash ^ words[index]) &* 0x0000_0100_0000_01B3
      hash ^= hash >> 29
    }
    return hash
  }

  static func jpeg(_ bitmap: CapturedBitmap, quality: Double) -> Data? {
    guard let image = bitmap.context.makeImage() else { return nil }
    let output = NSMutableData()
    guard
      let destination = CGImageDestinationCreateWithData(
        output as CFMutableData, "public.jpeg" as CFString, 1, nil)
    else { return nil }
    let options: [CFString: Any] = [
      kCGImageDestinationLossyCompressionQuality: quality,
      kCGImageDestinationOptimizeColorForSharing: false,
    ]
    CGImageDestinationAddImage(destination, image, options as CFDictionary)
    guard CGImageDestinationFinalize(destination) else { return nil }
    return output as Data
  }
}
