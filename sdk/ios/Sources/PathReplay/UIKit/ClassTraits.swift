#if canImport(UIKit) && !os(watchOS)
  import UIKit

  /// What replay needs to know about a view class, computed once per class.
  struct ClassTraits {
    enum Kind {
      case other, label, textField, textView, imageView, webView, swiftUIDrawing
    }

    var kind: Kind
    /// `String(describing:)` of the class, as selectors write it.
    var shortName: String
    /// Short and module-qualified names of the class and its superclasses up to `UIView`.
    var names: [String]
    /// A class from the SwiftUI module, whose content may be drawn in plain layers.
    var isSwiftUI: Bool
    /// Remote rules that can match this class.
    var candidates: [Int]
  }

  /// Per-class cache, so the hierarchy pass does no string work for classes it has seen.
  @MainActor
  final class ClassTraitsCache {
    private static let webViewClass: AnyClass? = NSClassFromString("WKWebView")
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
        full.hasPrefix("SwiftUI.") || full.hasPrefix("_TtC7SwiftUI")
        || full.hasPrefix("_TtGC7SwiftUI")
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
      } else if isSwiftUI, full.contains("DrawingView") || full.contains("TextView") {
        kind = .swiftUIDrawing
      } else {
        kind = .other
      }
      return ClassTraits(
        kind: kind, shortName: String(describing: type), names: names, isSwiftUI: isSwiftUI,
        candidates: rules.candidates(forClassNames: names))
    }
  }
#endif
