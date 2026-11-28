package com.risyadul.path.autocapture.internal

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PathRedactorTest {
    @Test
    fun idsEmailsAndTokensBecomePlaceholders() {
        val segments =
            listOf(
                "v1",
                "users",
                "12345",
                "orders",
                "3f2b8c1e-4d5a-4b6c-8d7e-9f0a1b2c3d4e",
                "items",
                "deadbeef01",
                "john.doe%40example.com",
                "STT11LP1234567890",
                "aB3dE5fG7hJ9kL1mN3pQ5rS7tU",
                "receipt",
            )

        assertEquals(
            "/v1/users/:id/orders/:id/items/:id/:id/:id/:id/receipt",
            PathRedactor.redact(segments),
        )
    }

    @Test
    fun wordsVersionsAndShortCodesStay() {
        assertEquals(
            "/api/v2/face/cafe/profile/settings",
            PathRedactor.redact(listOf("api", "v2", "face", "cafe", "profile", "settings")),
        )
    }

    @Test
    fun emptySegmentsAreDroppedAndEncodingIsKept() {
        assertEquals("/", PathRedactor.redact(listOf("")))
        assertEquals("/a/b%20c", PathRedactor.redact(listOf("a", "", "b%20c", "")))
    }

    @Test
    fun templatesLoseQueriesAndFragmentsAndMustBeAbsolute() {
        assertEquals("/v1/orders/{id}", PathRedactor.template("/v1/orders/{id}?x=1#top"))
        assertNull(PathRedactor.template("v1/orders"))
        assertNull(PathRedactor.template("//host/path"))
        assertNull(PathRedactor.template("/a b"))
        assertNull(PathRedactor.template(null))
    }
}
