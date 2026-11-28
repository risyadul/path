import CryptoKit
import Foundation

/// Builds `GET {endpoint}/v1/config` requests and the cache keys their responses are stored under.
package struct ConfigRequest: Equatable, Sendable {
  package static let path = "v1/config"

  package let endpoint: URL
  package let writeKey: String
  package let appVersion: String
  package let sdkName: String
  package let sdkVersion: String

  package init(
    endpoint: URL, writeKey: String, appVersion: String, sdkName: String, sdkVersion: String
  ) {
    self.endpoint = endpoint
    self.writeKey = writeKey
    // The query parameter must not be empty.
    self.appVersion = appVersion.isEmpty ? "unknown" : appVersion
    self.sdkName = sdkName
    self.sdkVersion = sdkVersion
  }

  /// Scoped to the project (a hash of endpoint and write key, never the key itself) and all three
  /// query values, as the spec requires for ETag reuse.
  package var cacheKey: String {
    let project = SHA256.hash(data: Data("\(endpoint.absoluteString)\n\(writeKey)".utf8))
      .map { String(format: "%02x", $0) }
      .joined()
    return "config:\(project):\(appVersion):\(sdkName):\(sdkVersion)"
  }

  package func make(etag: String?) -> URLRequest? {
    let url = endpoint.appendingPathComponent(Self.path)
    guard var components = URLComponents(url: url, resolvingAgainstBaseURL: false) else {
      return nil
    }
    components.queryItems = [
      URLQueryItem(name: "app_version", value: appVersion),
      URLQueryItem(name: "sdk_name", value: sdkName),
      URLQueryItem(name: "sdk_version", value: sdkVersion),
    ]
    guard let requestURL = components.url else { return nil }
    var request = URLRequest(url: requestURL)
    request.httpMethod = "GET"
    request.timeoutInterval = 30
    request.setValue("Bearer \(writeKey)", forHTTPHeaderField: "Authorization")
    if let etag {
      request.setValue(etag, forHTTPHeaderField: "If-None-Match")
    }
    return request
  }
}

/// A stored configuration response for one cache key.
package struct CachedConfig: Codable, Equatable, Sendable {
  package var etag: String?
  package var body: Data
}
