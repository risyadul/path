package com.risyadul.path.autocapture.internal

import com.risyadul.path.internal.capture.Interaction
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ElementBuilderTest {
    private class DecorView

    private class LinearLayout

    private class CardView

    private class Button

    private val builder = ElementBuilder()

    @Test
    fun selectorRunsFromTheRootToTheTargetAndNodesRunTargetFirst() {
        val tap =
            tap(
                listOf(
                    node(CardView::class.java, index = 2, resName = "cvPickup", text = "Book pickup", label = "Pickup"),
                    node(LinearLayout::class.java, index = 0),
                    node(DecorView::class.java, index = 0),
                ),
            )

        val event = builder.build(tap)
        val element = event.element

        assertEquals("\$tap", event.name)
        assertEquals("[root]>LinearLayout:eq(0)>CardView:eq(2)#cvPickup", element.selector)
        assertEquals(listOf("CardView", "LinearLayout", "DecorView"), element.nodes.map { it.className })
        assertEquals("cvPickup", element.nodes[0].resId)
        assertEquals("Book pickup", element.nodes[0].text)
        assertEquals("Pickup", element.nodes[0].a11yLabel)
        assertEquals(2, element.nodes[0].index)
        assertEquals("cp.id", element.pathId)
        assertEquals(Interaction.TAP, element.interaction)
    }

    @Test
    fun positionsAndBoundsAreInDpRelativeToTheTarget() {
        val element = builder.build(tap(listOf(node(Button::class.java)), density = 2f)).element

        assertEquals(10.0, element.xDp, 0.0)
        assertEquals(5.0, element.yDp, 0.0)
        assertEquals(40.0, element.bounds.x, 0.0)
        assertEquals(100.0, element.bounds.y, 0.0)
        assertEquals(60.0, element.bounds.width, 0.0)
        assertEquals(24.0, element.bounds.height, 0.0)
    }

    @Test
    fun onlyTheFirstFourOfAtMostThirtyNodesCarryTextAndStringsAreCutTo64CodePoints() {
        val emoji = "😀".repeat(100)
        val nodes = List(40) { node(LinearLayout::class.java, index = it, text = emoji, label = emoji) }

        val element = builder.build(tap(nodes)).element

        assertEquals(30, element.nodes.size)
        assertTrue(element.nodes.take(4).all { it.text == "😀".repeat(64) })
        assertTrue(element.nodes.drop(4).all { it.text == null })
        assertTrue(element.nodes.all { it.a11yLabel == "😀".repeat(64) })
    }

    @Test
    fun longSelectorsAreCutFromTheRootSide() {
        val nodes = List(60) { node(LinearLayout::class.java, index = it) } + node(DecorView::class.java)

        val selector = builder.build(tap(nodes)).element.selector

        assertTrue(selector.length <= 255)
        assertTrue(selector, selector.startsWith("…>"))
        assertTrue(selector, selector.endsWith(">LinearLayout:eq(0)"))
    }

    @Test
    fun resolverNamesAreUsedAsGiven() {
        val nodes =
            listOf(
                CapturedNode(null, "Compose:Button", -1, "pay", null, "Pay", 1),
                node(DecorView::class.java),
            )

        val element = builder.build(tap(nodes)).element

        assertEquals("[root]>Compose:Button:eq(1)#pay", element.selector)
        assertEquals("pay", element.nodes[0].resId)
    }

    @Test
    fun deadAndRageTapsBecomeStringProperties() {
        val first = builder.build(tap(listOf(node(Button::class.java)), uptime = 1_000, isDead = true))
        builder.build(tap(listOf(node(Button::class.java)), uptime = 1_300))
        val third = builder.build(tap(listOf(node(Button::class.java)), uptime = 1_600))

        assertEquals(mapOf("\$rage_tap" to "false", "\$dead_tap" to "true"), first.properties)
        assertEquals(mapOf("\$rage_tap" to "true", "\$dead_tap" to "false"), third.properties)
    }

    @Test
    fun longPressesAreNamedAndNeverRageTaps() {
        val detector = RageTapDetector()
        val builder = ElementBuilder(detector)
        repeat(3) { builder.build(tap(listOf(node(Button::class.java)), uptime = 1_000L + it)) }

        val press =
            builder.build(
                tap(listOf(node(Button::class.java)), uptime = 1_010, interaction = Interaction.LONG_PRESS),
            )

        assertEquals("\$long_press", press.name)
        assertEquals("false", press.properties["\$rage_tap"])
    }

    @Test
    fun rageTapsNeedThreeTapsWithinOneSecondAndThirtyDp() {
        val detector = RageTapDetector()
        assertFalse(detector.onTap(0, 0.0, 0.0))
        assertFalse(detector.onTap(400, 50.0, 0.0))
        assertFalse(detector.onTap(800, 0.0, 10.0))
        assertTrue(detector.onTap(900, 5.0, 5.0))
        assertFalse(detector.onTap(2_500, 5.0, 5.0))
    }

    @Test
    fun cutNeverSplitsSurrogatePairs() {
        assertEquals("a😀", ElementBuilder.cut("a😀b", 2))
    }

    @Suppress("LongParameterList")
    private fun tap(
        nodes: List<CapturedNode>,
        density: Float = 1f,
        uptime: Long = 0,
        isDead: Boolean = false,
        interaction: Interaction = Interaction.TAP,
    ) = RawTap(
        at = 0,
        uptime = uptime,
        interaction = interaction,
        density = density,
        windowX = 100f,
        windowY = 210f,
        nodes = nodes,
        resolvedCount = 0,
        pathId = "cp.id",
        targetLeft = 80f,
        targetTop = 200f,
        targetWidth = 120f,
        targetHeight = 48f,
        isDead = isDead,
        resources = null,
    )

    private fun node(
        type: Class<*>,
        index: Int = 0,
        resName: String? = null,
        text: String? = null,
        label: String? = null,
    ) = CapturedNode(type, null, -1, resName, label, text, index)
}
