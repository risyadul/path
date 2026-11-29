package com.risyadul.path.compose.internal

import android.os.Looper
import android.view.View
import android.view.ViewGroup
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.ui.Modifier
import androidx.compose.ui.node.RootForTest
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.risyadul.path.autocapture.internal.ResolvedTarget
import com.risyadul.path.compose.pathId
import com.risyadul.path.compose.pathMask
import com.risyadul.path.internal.capture.Interaction
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(qualifiers = "w400dp-h1000dp-mdpi")
class ComposeTapResolverTest {
    private val activity =
        Robolectric.buildActivity(ComponentActivity::class.java).setup().get().apply {
            setContent {
                Column {
                    Box(
                        Modifier
                            .size(100.dp)
                            .testTag("pay")
                            .clickable {}
                            .semantics { contentDescription = "Pay" },
                    ) {
                        BasicText("Pay now")
                    }
                    Box(
                        Modifier
                            .size(100.dp)
                            .pathId("checkout.card")
                            .pathMask()
                            .clickable {},
                    ) { BasicText("4111") }
                    BasicTextField("secret", {}, Modifier.size(100.dp))
                    Box(Modifier.size(100.dp)) { BasicText("Static") }
                    Box(Modifier.size(100.dp).clickable(role = Role.Button) {}) { BasicText("PIN 4821") }
                }
            }
        }
    private val root: View

    init {
        shadowOf(Looper.getMainLooper()).idle()
        root = checkNotNull(findRoot(activity.window.decorView))
    }

    private fun resolve(
        row: Int,
        offset: Float = 50f,
    ): ResolvedTarget = checkNotNull(ComposeTapResolver().resolve(root, offset, row * 100f + offset, Interaction.TAP))

    @Test
    fun theClickableNodeIsTheTargetWithItsOwnLabelAndTestTag() {
        val target = resolve(0)

        assertTrue(target.isClickable)
        assertNull("the children's merged text is never read", target.nodes[0].text)
        assertEquals("Pay", target.nodes[0].label)
        assertEquals("pay", target.nodes[0].resName)
        assertEquals("pay", target.pathId)
        assertEquals("Compose:Root", target.nodes.last().name)
        assertEquals(0f, target.top)
        assertEquals(100f, target.width)
    }

    @Test
    fun pathIdWinsAndMaskedTextIsNeverRead() {
        val target = resolve(1)

        assertTrue(target.isClickable)
        assertEquals("checkout.card", target.pathId)
        assertNull(target.nodes[0].text)
        assertEquals(100f, target.top)
    }

    @Test
    fun textFieldsNeverReportTheirValue() {
        val target = resolve(2)

        assertTrue(target.nodes.none { it.text == "secret" })
    }

    @Test
    fun tapsOnNonClickableNodesAreDead() {
        val onText = resolve(3, offset = 3f)
        val beside = resolve(3)

        assertFalse(onText.isClickable)
        assertEquals("Static", onText.nodes[0].text)
        assertFalse(beside.isClickable)
        assertEquals("Compose:Root", beside.nodes[0].name)
    }

    @Test
    fun aClickableNodeIsNamedByItsRoleNotByItsChildrensText() {
        val target = resolve(4)

        assertTrue(target.isClickable)
        assertEquals("Compose:Button", target.nodes[0].name)
        assertTrue(target.nodes.none { it.text == "PIN 4821" || it.label == "PIN 4821" })
    }

    @Test
    fun otherViewsAreNotResolved() {
        assertNull(ComposeTapResolver().resolve(View(activity), 1f, 1f, Interaction.TAP))
    }

    private fun findRoot(view: View): View? {
        if (view is RootForTest) return view
        if (view !is ViewGroup) return null
        return (0 until view.childCount).firstNotNullOfOrNull { findRoot(view.getChildAt(it)) }
    }
}
