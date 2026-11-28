import Foundation
import Testing

@testable import PathAutocapture

struct URLPathRedactorTests {
  @Test(arguments: [
    ("https://api.example.com/v1/orders/12345?token=abc#frag", "/v1/orders/:id"),
    ("https://api.example.com/v2/users/me@example.com/profile", "/v2/users/:id/profile"),
    ("https://api.example.com/v2/users/me%40example.com", "/v2/users/:id"),
    (
      "https://api.example.com/shipments/6F9619FF-8B86-D011-B42D-00C04FC964FF/track",
      "/shipments/:id/track"
    ),
    ("https://api.example.com/shipments/STT12345678", "/shipments/:id"),
    ("https://api.example.com/auth/eyJhbGciOiJIUzI1NiJ9abc/refresh", "/auth/:id/refresh"),
    ("https://api.example.com/oauth2/v1/token", "/oauth2/v1/token"),
    ("https://api.example.com/api-v2-beta/items", "/api-v2-beta/items"),
    ("https://api.example.com", "/"),
    ("https://api.example.com/", "/"),
    ("https://api.example.com//double/slash", "/double/slash"),
  ])
  func redactsIdentifiersQueriesAndFragments(url: String, expected: String) throws {
    #expect(URLPathRedactor.path(of: try #require(URL(string: url))) == expected)
  }

  @Test func capsTheLengthAndDropsWhitespace() {
    let long = "/" + String(repeating: "segment/", count: 200)
    #expect(URLPathRedactor.redact(long).count == 1024)
    #expect(URLPathRedactor.redact("/a b/c\td") == "/ab/cd")
    #expect(URLPathRedactor.redact("") == "/")
  }
}
