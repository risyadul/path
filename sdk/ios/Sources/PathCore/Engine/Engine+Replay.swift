import Foundation

/// Device context a replay chunk carries; the same values analytics events report.
package struct ReplayDeviceContext: Equatable, Sendable {
  package var appVersion: String
  package var appBuild: String
  package var osName: String
  package var osVersion: String
  package var deviceModel: String
  package var sdkName: String
  package var sdkVersion: String

  package init(
    appVersion: String, appBuild: String, osName: String, osVersion: String,
    deviceModel: String, sdkName: String, sdkVersion: String
  ) {
    self.appVersion = appVersion
    self.appBuild = appBuild
    self.osName = osName
    self.osVersion = osVersion
    self.deviceModel = deviceModel
    self.sdkName = sdkName
    self.sdkVersion = sdkVersion
  }
}

/// The engine state `PathReplay` gates on, read on the SDK queue.
package struct ReplayHostState: Equatable, Sendable {
  /// `Path.setup` finished and storage is open.
  package var isConfigured = false
  /// Analytics consent. Replay also needs its own consent.
  package var isOptedIn = false
  /// Remote kill switch or blocked app version.
  package var isRemotelyDisabled = false
  /// The process-wide kill switch.
  package var isTripped = false
  /// The collector rejected the write key or endpoint for this process.
  package var isUploadPaused = false
  package var endpoint: URL?
  package var writeKey: String?
  package var config = RemoteConfig()
  package var sessionID: String?
  package var anonymousID = ""
  package var userID: String?
  /// `wifi`, `cellular`, `ethernet`, `other`, `none` or `unknown`.
  package var networkType = "unknown"
  package var context = ReplayDeviceContext(
    appVersion: "", appBuild: "", osName: "", osVersion: "", deviceModel: "", sdkName: "",
    sdkVersion: "")

  package init() {}
}

/// An analytics event the engine queued, reported so replay can put it on its timeline.
package struct RecordedEvent: Equatable, Sendable {
  package var eventID: String
  package var name: String
  package var type: String
  package var sessionID: String
  package var anonymousID: String
  package var date: Date
  package var screenName: String
  package var screenSeq: Int

  package init(
    eventID: String, name: String, type: String, sessionID: String, anonymousID: String,
    date: Date, screenName: String, screenSeq: Int
  ) {
    self.eventID = eventID
    self.name = name
    self.type = type
    self.sessionID = sessionID
    self.anonymousID = anonymousID
    self.date = date
    self.screenName = screenName
    self.screenSeq = screenSeq
  }
}

extension Engine {
  /// Calls `completion` on the SDK queue with the current state. With a date, replay activity
  /// first counts as session activity (rotating an idle session), as user interaction does; this
  /// happens only while analytics capture is allowed.
  package func readReplayState(
    touchingSessionAt date: Date?,
    _ completion: @escaping @Sendable (ReplayHostState) -> Void
  ) {
    queue.async { [self] in
      if let date, store != nil, isCapturing, !isTripped {
        if state.session.touch(at: date).didRotate {
          state.screen.startSession()
        }
        do {
          try saveState()
        } catch {
          trip(error)
        }
      }
      completion(replayHostState)
    }
  }

  /// Replaces the observer that hears about every queued event, on the SDK queue.
  package func setRecordedEventObserver(_ observer: (@Sendable (RecordedEvent) -> Void)?) {
    queue.async { [self] in recordedEventObserver = observer }
  }

  private var replayHostState: ReplayHostState {
    var host = ReplayHostState()
    host.isConfigured = configuration != nil && store != nil
    host.isOptedIn = state.isOptedIn
    host.isRemotelyDisabled = isRemotelyDisabled
    host.isTripped = isTripped
    host.isUploadPaused = isUploadPaused
    host.endpoint = configuration?.endpoint
    host.writeKey = configuration?.writeKey
    host.config = remoteConfig
    host.sessionID = state.session.id
    host.anonymousID = state.anonymousID
    host.userID = state.userID
    host.networkType = builder.context.network.type
    let context = builder.context
    host.context = ReplayDeviceContext(
      appVersion: context.app.version, appBuild: context.app.build, osName: context.os.name,
      osVersion: context.os.version, deviceModel: context.device.model,
      sdkName: context.sdk.name, sdkVersion: context.sdk.version)
    return host
  }

  func notifyRecorded(_ event: WireEvent, at date: Date) {
    recordedEventObserver?(
      RecordedEvent(
        eventID: event.eventID, name: event.event, type: event.type.rawValue,
        sessionID: event.sessionID, anonymousID: event.anonymousID, date: date,
        screenName: event.screen.name, screenSeq: event.screen.seq))
  }
}
