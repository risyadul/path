package com.risyadul.path.compose

import androidx.navigation.NavDestination
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PathComposeTest {
    @Test
    fun screensUseRoutePatternsNeverArguments() {
        val detail = NavDestination("composable").apply { route = "orders/{orderId}?tab={tab}" }

        assertEquals("orders/{orderId}?tab={tab}", PathCompose.screenName(detail, null))
        assertEquals(
            "Order Detail",
            PathCompose.screenName(detail) { if (it.startsWith("orders/")) "Order Detail" else null },
        )
    }

    @Test
    fun destinationsWithoutRoutesFallBackToTheirLabel() {
        val labelled = NavDestination("fragment").apply { label = "Settings" }
        val unnamed = NavDestination("fragment")

        assertEquals("Settings", PathCompose.screenName(labelled, null))
        assertNull(PathCompose.screenName(unnamed, null))
    }
}
