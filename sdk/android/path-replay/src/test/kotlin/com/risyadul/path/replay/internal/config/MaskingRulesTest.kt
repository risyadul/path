package com.risyadul.path.replay.internal.config

import org.json.JSONArray
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

@RunWith(RobolectricTestRunner::class)
class MaskingRulesTest {
    private class FakeSubject(
        override val pathId: String? = null,
        override val simpleName: String = "TextView",
        override val classNames: Array<String> =
            arrayOf(simpleName, "android.widget.$simpleName", "View", "android.view.View"),
        private val selector: String = "[root]>$simpleName:eq(0)",
    ) : RuleSubject {
        override fun selector(): String = selector
    }

    private fun rules(json: String) = MaskingRules.parse(JSONArray(json))

    @Test
    fun `class rules match superclasses by simple or qualified name`() {
        val rules = rules("""[{"match":{"class":"View"},"action":"mask"}]""")
        assertEquals(MaskingRules.DECISION_MASK, rules.decide(FakeSubject()))
        val qualified = rules("""[{"match":{"class":"android.widget.TextView"},"action":"unmask"}]""")
        assertEquals(MaskingRules.DECISION_UNMASK, qualified.decide(FakeSubject()))
    }

    @Test
    fun `rules matching on class alone are class-only`() {
        assertTrue(rules("""[{"match":{"class":"TextView"},"action":"unmask"}]""").isClassOnly)
        assertTrue(MaskingRules.EMPTY.isClassOnly)
        assertFalse(rules("""[{"match":{"path_id":"pay"},"action":"mask"}]""").isClassOnly)
        assertFalse(
            rules(
                """[{"match":{"class":"TextView","selector":"[root]>TextView:eq(0)"},"action":"mask"}]""",
            ).isClassOnly,
        )
    }

    @Test
    fun `every supplied criterion must match`() {
        val rules = rules("""[{"match":{"class":"TextView","path_id":"pay"},"action":"unmask"}]""")
        assertEquals(MaskingRules.DECISION_NONE, rules.decide(FakeSubject(pathId = "other")))
        assertEquals(MaskingRules.DECISION_UNMASK, rules.decide(FakeSubject(pathId = "pay")))
    }

    @Test
    fun `selector rules compare the full selector`() {
        val selector = "[root]>LinearLayout:eq(0)>CardView:eq(0)#demoPickup"
        val rules = rules("""[{"match":{"selector":"$selector"},"action":"unmask"}]""")
        val card = FakeSubject(simpleName = "CardView", selector = selector)
        val otherCard = FakeSubject(simpleName = "CardView", selector = "[root]>LinearLayout:eq(0)>CardView:eq(1)")
        assertEquals(MaskingRules.DECISION_UNMASK, rules.decide(card))
        assertEquals(MaskingRules.DECISION_NONE, rules.decide(otherCard))
    }

    @Test
    fun `mask beats unmask on the same view`() {
        val rules =
            rules(
                """[{"match":{"path_id":"pay"},"action":"unmask"},{"match":{"class":"TextView"},"action":"mask"}]""",
            )
        assertEquals(MaskingRules.DECISION_MASK, rules.decide(FakeSubject(pathId = "pay")))
    }

    @Test
    fun `unmask rules with unknown keys or fields are discarded`() {
        val rules =
            rules(
                """[
                  {"match":{"class":"TextView","text":"x"},"action":"unmask"},
                  {"match":{"class":"TextView"},"action":"unmask","when":"always"}
                ]""",
            )
        assertTrue(rules.isEmpty)
        assertEquals(MaskingRules.DECISION_NONE, rules.decide(FakeSubject()))
        assertEquals(0, rules.fallbackCount)
    }

    @Test
    fun `unknown action masks with the known criteria`() {
        val rules = rules("""[{"match":{"class":"TextView","text":"x"},"action":"blur"}]""")
        assertFalse(rules.isMaskAll)
        assertEquals(MaskingRules.DECISION_MASK, rules.decide(FakeSubject()))
        assertEquals(MaskingRules.DECISION_NONE, rules.decide(FakeSubject(simpleName = "ImageView")))
    }

    @Test
    fun `mask rule with only unknown criteria masks everything and is counted`() {
        val rules =
            rules(
                """[
                  {"match":{"accessibility_role":"secret"},"action":"mask"},
                  {"match":{"class":42},"action":"mask"},
                  {"action":"mask"},
                  {"match":{"class":"TextView"},"action":"unmask"}
                ]""",
            )
        assertTrue(rules.isMaskAll)
        assertEquals(3, rules.fallbackCount)
    }

    @Test
    fun `selectors without a class segment are still checked`() {
        val rules = rules("""[{"match":{"selector":"[root]"},"action":"mask"}]""")
        assertEquals(MaskingRules.DECISION_MASK, rules.decide(FakeSubject(selector = "[root]")))
    }

    @Test
    fun `last segment class is parsed from selectors`() {
        assertEquals("CardView", MaskingRules.lastSegmentClass("[root]>LinearLayout:eq(0)>CardView:eq(0)#demoPickup"))
        assertEquals("Button", MaskingRules.lastSegmentClass("…>Button#pay"))
        assertEquals(null, MaskingRules.lastSegmentClass("[root]"))
    }
}
