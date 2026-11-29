package com.risyadul.path.autocapture.internal

import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ListView
import android.widget.TextView
import com.risyadul.path.internal.capture.Interaction
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(qualifiers = "w400dp-h1000dp-mdpi")
class TapCapturerTest {
    private val activity = Robolectric.buildActivity(TapTestActivity::class.java).setup().get()
    private val root = activity.window.decorView

    private fun capture(
        row: Int,
        resolvers: List<TapTargetResolver> = emptyList(),
        deadTaps: Boolean = true,
        interaction: Interaction = Interaction.TAP,
        isSecure: Boolean = false,
    ): RawTap? =
        TapCapturer({ resolvers }, deadTaps).capture(root, 50f, activity.rowCenterY(row), interaction, 7L, 9L, isSecure)

    @Test
    fun tapsOnChildrenAttributeToTheNearestClickableAncestor() {
        val tap = checkNotNull(capture(0))

        assertFalse(tap.isDead)
        assertSame(LinearLayout::class.java, tap.nodes[0].type)
        assertEquals(android.R.id.button1, tap.nodes[0].resId)
        assertEquals("Pickup card", tap.nodes[0].label)
        assertNull("the card's child text is never read", tap.nodes[0].text)
        assertEquals("home.pickup", tap.pathId)
        assertEquals(root.javaClass, tap.nodes.last().type)
        assertEquals(activity.card.width.toFloat(), tap.targetWidth)
        assertEquals(50f, tap.windowX - tap.targetLeft)
        assertEquals(50f, tap.windowY - tap.targetTop)
        assertEquals(7L, tap.at)
        assertEquals(9L, tap.uptime)
    }

    @Test
    fun theTargetsOwnLabelIsRead() {
        val tap = checkNotNull(capture(1))

        assertSame(Button::class.java, tap.nodes[0].type)
        assertEquals("Pay now", tap.nodes[0].text)
        assertEquals(1, tap.nodes[0].index)
        assertNull(tap.pathId)
    }

    @Test
    fun inputPasswordAndMaskedTextIsNeverRead() {
        val input = checkNotNull(capture(2))
        val password = checkNotNull(capture(3))
        val masked = checkNotNull(capture(4))

        assertTrue(input.nodes.none { it.text == "secret value" })
        assertTrue(EditText::class.java.isAssignableFrom(checkNotNull(input.nodes[0].type)))
        assertNull(input.nodes[0].text)
        assertSame(TextView::class.java, password.nodes[0].type)
        assertNull(password.nodes[0].text)
        assertSame(Button::class.java, masked.nodes[0].type)
        assertNull(masked.nodes[0].text)
        assertNull(masked.nodes[1].label)
    }

    @Test
    fun tapsWithoutAnEnabledClickableAncestorAreDead() {
        val tap = checkNotNull(capture(5))

        assertTrue(tap.isDead)
        assertSame(Button::class.java, tap.nodes[0].type)
        assertNull(capture(5, deadTaps = false))
    }

    @Test
    fun listRowsWithAnItemListenerAreTheTarget() {
        val tap = checkNotNull(capture(6))

        assertFalse(tap.isDead)
        assertSame(ListView::class.java, tap.nodes[1].type)
        assertEquals("Row ${tap.nodes[0].index}", tap.nodes[0].text)
    }

    @Test
    fun resolversSupplyNodesInsideTheirViews() {
        val inner = CapturedNode(null, "Compose:Button", -1, "pay", "Pay", "Pay", 2)
        val resolver =
            TapTargetResolver { view, x, _, _ ->
                if (view is Button) ResolvedTarget(listOf(inner), true, "checkout.pay", x - 5f, 10f, 20f, 30f) else null
            }

        val tap = checkNotNull(capture(1, listOf(resolver)))

        assertEquals(1, tap.resolvedCount)
        assertSame(inner, tap.nodes[0])
        assertSame(Button::class.java, tap.nodes[1].type)
        assertEquals("checkout.pay", tap.pathId)
        assertEquals(5f, tap.windowX - tap.targetLeft)
        assertEquals(20f, tap.targetWidth)
    }

    @Test
    fun tapsOnSecureWindowsCarryNoTextOrLabels() {
        val inner = CapturedNode(null, "Compose:Button", -1, "pay", "Pay", "Pay", 2)
        val resolver =
            TapTargetResolver { view, x, _, _ ->
                if (view is Button) ResolvedTarget(listOf(inner), true, null, x, 0f, 1f, 1f) else null
            }

        val card = checkNotNull(capture(0, isSecure = true))
        val pay = checkNotNull(capture(1, isSecure = true))
        val resolved = checkNotNull(capture(1, listOf(resolver), isSecure = true))

        for (tap in listOf(card, pay, resolved)) {
            assertTrue(tap.nodes.all { it.text == null && it.label == null })
        }
        assertSame(Button::class.java, pay.nodes[0].type)
        assertEquals("home.pickup", card.pathId)
        assertEquals("pay", resolved.nodes[0].resName)
    }
}
