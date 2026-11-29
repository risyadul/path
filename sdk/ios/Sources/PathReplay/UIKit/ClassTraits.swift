#if canImport(UIKit) && !os(watchOS)
  import ObjectiveC
  import UIKit

  /// What replay needs to know about a view class, computed once per class.
  struct ClassTraits {
    enum Kind {
      case other, label, textField, textView, imageView, webView, video, swiftUISecure
      case swiftUIDrawing
      /// The view's own layer is a `CATextLayer`.
      case textLayer
      /// An app class (not an OS framework's) that overrides `draw(_:)`.
      case customDrawn
    }

    var kind: Kind
    /// `String(describing:)` of the class, as selectors write it.
    var shortName: String
    /// Short and module-qualified names of the class and its superclasses up to `UIView`.
    var names: [String]
    /// A class from the SwiftUI modules, whose content is drawn in plain layers.
    var isSwiftUI: Bool
    /// Remote rules that can match this class.
    var candidates: [Int]
  }

  /// Per-class cache, so the hierarchy pass does no string work for classes it has seen.
  @MainActor
  final class ClassTraitsCache {
    private static let webViewClass: AnyClass? = NSClassFromString("WKWebView")
    private static let videoLayerClasses: [NSObject.Type] =
      ["AVPlayerLayer", "AVSampleBufferDisplayLayer"].compactMap {
        NSClassFromString($0) as? NSObject.Type
      }
    private static let swiftUIPrefixes = [
      "SwiftUI.", "_TtC7SwiftUI", "_TtGC7SwiftUI", "SwiftUICore.", "_TtC11SwiftUICore",
      "_TtGC11SwiftUICore",
    ]
    private var cache: [ObjectIdentifier: ClassTraits] = [:]
    private(set) var rules = MaskRuleSet.empty

    func setRules(_ rules: MaskRuleSet) {
      guard rules != self.rules else { return }
      self.rules = rules
      for (key, value) in cache {
        cache[key]?.candidates = rules.candidates(forClassNames: value.names)
      }
    }

    func traits(for view: UIView) -> ClassTraits {
      let type: AnyClass = Swift.type(of: view)
      let key = ObjectIdentifier(type)
      if let cached = cache[key] { return cached }
      let computed = Self.compute(type, view: view, rules: rules)
      cache[key] = computed
      return computed
    }

    private static func compute(_ type: AnyClass, view: UIView, rules: MaskRuleSet)
      -> ClassTraits
    {
      var names: [String] = []
      var current: AnyClass? = type
      while let cls = current {
        let full = NSStringFromClass(cls)
        names.append(full)
        if let dot = full.lastIndex(of: ".") {
          names.append(String(full[full.index(after: dot)...]))
        }
        if cls == UIView.self { break }
        current = class_getSuperclass(cls)
      }
      let full = NSStringFromClass(type)
      let isSwiftUI =
        swiftUIPrefixes.contains(where: full.hasPrefix) || full.contains("UIHostingView")
      let layerClass = (type as? UIView.Type)?.layerClass as? NSObject.Type
      // Without generic arguments, which can name other views (`_UIHostingView<SecureField…>`).
      let shortName = String(describing: type)
      let baseName = shortName.firstIndex(of: "<").map { String(shortName[..<$0]) } ?? shortName
      let kind: ClassTraits.Kind
      if view is UILabel {
        kind = .label
      } else if view is UITextField {
        kind = .textField
      } else if view is UITextView {
        kind = .textView
      } else if view is UIImageView {
        kind = .imageView
      } else if let webView = webViewClass, view.isKind(of: webView) {
        kind = .webView
      } else if let layerClass, layerClass.isSubclass(of: CATextLayer.self) {
        kind = .textLayer
      } else if let layerClass, videoLayerClasses.contains(where: { layerClass.isSubclass(of: $0) })
      {
        kind = .video
      } else if isSwiftUI, baseName.contains("Secure") {
        kind = .swiftUISecure
      } else if isSwiftUI, baseName.contains("DrawingView") || baseName.contains("TextView") {
        kind = .swiftUIDrawing
      } else if !isSwiftUI, overridesDrawInAppCode(type) {
        kind = .customDrawn
      } else {
        kind = .other
      }
      return ClassTraits(
        kind: kind, shortName: shortName, names: names, isSwiftUI: isSwiftUI,
        candidates: rules.candidates(forClassNames: names))
    }

    private static let drawSelector = #selector(UIView.draw(_:))
    private static let baseDraw = class_getMethodImplementation(UIView.self, drawSelector)

    /// Whether the class that provides `draw(_:)` for `type` is outside the OS frameworks.
    private static func overridesDrawInAppCode(_ type: AnyClass) -> Bool {
      guard let draw = class_getMethodImplementation(type, drawSelector), draw != baseDraw
      else { return false }
      var owner: AnyClass = type
      while let superclass = class_getSuperclass(owner),
        class_getMethodImplementation(superclass, drawSelector) == draw
      {
        owner = superclass
      }
      return !Bundle(for: owner).bundlePath.contains("/System/Library/")
    }
  }
#endif
