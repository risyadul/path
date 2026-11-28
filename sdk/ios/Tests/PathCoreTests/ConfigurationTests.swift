import Foundation
import Testing

@testable import PathCore

struct ConfigurationTests {
  @Test func liveSessionKeepsNoCredentialsCookiesOrCacheAndGivesUpAfterAMinute() {
    let configuration = EngineEnvironment.live.makeURLSession().configuration
    #expect(configuration.timeoutIntervalForResource == 60)
    #expect(configuration.urlCredentialStorage == nil)
    #expect(configuration.httpShouldSetCookies == false)
    #expect(configuration.httpCookieStorage == nil)
    #expect(configuration.urlCache == nil)
  }

  @Test(arguments: [
    (15.0, 15.0), (0.2, 1.0), (-5, 1), (1, 1), (3600, 3600), (86_400, 3600),
    (.infinity, 15), (-.infinity, 15), (.nan, 15),
  ])
  func clampsTheFlushInterval(requested: TimeInterval, effective: TimeInterval) {
    #expect(PathOptions(flushInterval: requested).effectiveFlushInterval == effective)
  }
}
