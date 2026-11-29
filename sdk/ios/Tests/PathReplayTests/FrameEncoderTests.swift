import CoreGraphics
import Foundation
import ImageIO
import Testing

@testable import PathReplay

@Suite("Replay frame encoding")
struct FrameEncoderTests {
  /// BGRA bytes of one pixel, top-left origin.
  private static func pixel(_ bitmap: CapturedBitmap, x: Int, y: Int) -> [UInt8] {
    let context = bitmap.context
    let bytes = context.data!.assumingMemoryBound(to: UInt8.self)
    // The context stores rows bottom-up relative to CoreGraphics coordinates; row 0 in memory
    // is the top row of the image.
    let offset = y * context.bytesPerRow + x * 4
    return Array(UnsafeBufferPointer(start: bytes + offset, count: 4))
  }

  private static func white(width: Int = 100, height: Int = 200) -> CapturedBitmap {
    let bitmap = CapturedBitmap(widthPx: width, heightPx: height)!
    bitmap.context.setFillColor(CGColor(gray: 1, alpha: 1))
    bitmap.context.fill(CGRect(x: 0, y: 0, width: width, height: height))
    return bitmap
  }

  @Test func paintsMasksWithATopLeftOrigin() {
    let bitmap = Self.white()
    FrameEncoder.paintMasks([CGRect(x: 10, y: 20, width: 30, height: 40)], into: bitmap)
    let mask = Self.pixel(bitmap, x: 15, y: 25)
    #expect(mask[1] == mask[2] && mask[1] < 0xA0)  // grey (BGRA), not white
    #expect(Self.pixel(bitmap, x: 15, y: 70) == [0xFF, 0xFF, 0xFF, 0xFF])  // below the mask
    #expect(Self.pixel(bitmap, x: 5, y: 25) == [0xFF, 0xFF, 0xFF, 0xFF])  // left of the mask
    #expect(Self.pixel(bitmap, x: 39, y: 59) == mask)  // the far corner is inside
  }

  @Test func maskedContentDoesNotChangeTheHash() {
    let first = Self.white()
    first.context.setFillColor(CGColor(red: 1, green: 0, blue: 0, alpha: 1))
    first.context.fill(CGRect(x: 10, y: 150, width: 20, height: 20))  // y up: top area
    let second = Self.white()
    second.context.setFillColor(CGColor(red: 0, green: 0, blue: 1, alpha: 1))
    second.context.fill(CGRect(x: 10, y: 150, width: 20, height: 20))
    #expect(FrameEncoder.hash(first) != FrameEncoder.hash(second))
    let mask = [CGRect(x: 0, y: 0, width: 50, height: 60)]
    FrameEncoder.paintMasks(mask, into: first)
    FrameEncoder.paintMasks(mask, into: second)
    #expect(FrameEncoder.hash(first) == FrameEncoder.hash(second))
  }

  @Test func encodesAJPEGOfTheBitmapSize() throws {
    let bitmap = Self.white(width: 360, height: 780)
    let jpeg = try #require(FrameEncoder.jpeg(bitmap, quality: 0.4))
    #expect(Array(jpeg.prefix(3)) == [0xFF, 0xD8, 0xFF])
    let source = try #require(CGImageSourceCreateWithData(jpeg as CFData, nil))
    let properties = try #require(
      CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any])
    #expect(properties[kCGImagePropertyPixelWidth] as? Int == 360)
    #expect(properties[kCGImagePropertyPixelHeight] as? Int == 780)
    #expect(jpeg.count < 20_000)
  }
}
