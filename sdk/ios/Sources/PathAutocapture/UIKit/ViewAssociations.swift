#if canImport(UIKit)
  import ObjectiveC
  import UIKit

  private enum AssociationKeys {
    nonisolated(unsafe) static let pathID = UnsafeRawPointer(
      UnsafeMutableRawPointer.allocate(byteCount: 1, alignment: 1))
    nonisolated(unsafe) static let masked = UnsafeRawPointer(
      UnsafeMutableRawPointer.allocate(byteCount: 1, alignment: 1))
  }

  extension UIView {
    /// A stable element ID reported as `path_id` for taps on this view or its descendants.
    /// Use it for heatmap zones and defined events that must survive layout changes.
    public var pathId: String? {
      get { objc_getAssociatedObject(self, AssociationKeys.pathID) as? String }
      set {
        objc_setAssociatedObject(
          self, AssociationKeys.pathID, newValue, .OBJC_ASSOCIATION_COPY_NONATOMIC)
      }
    }

    /// When true, Path never captures the text or accessibility label of this view or of any
    /// view inside it. Text inputs are always treated as masked.
    public var pathMasked: Bool {
      get { (objc_getAssociatedObject(self, AssociationKeys.masked) as? Bool) ?? false }
      set {
        objc_setAssociatedObject(
          self, AssociationKeys.masked, newValue ? true : nil, .OBJC_ASSOCIATION_RETAIN_NONATOMIC)
      }
    }
  }

  /// Adopt in a view controller to name its screen. Return nil to not record the controller as
  /// a screen. A non-nil name is recorded even for controllers Path would otherwise skip, such
  /// as children of custom containers.
  @MainActor
  public protocol PathScreenNameProviding: AnyObject {
    var pathScreenName: String? { get }
  }
#endif
