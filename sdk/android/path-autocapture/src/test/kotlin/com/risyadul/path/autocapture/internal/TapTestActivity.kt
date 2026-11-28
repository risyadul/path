package com.risyadul.path.autocapture.internal

import android.app.Activity
import android.os.Bundle
import android.text.InputType
import android.view.View
import android.view.ViewGroup
import android.widget.AdapterView
import android.widget.ArrayAdapter
import android.widget.Button
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.ListView
import android.widget.TextView
import com.risyadul.path.autocapture.pathId
import com.risyadul.path.autocapture.pathMask

/**
 * A fixed layout at known pixel positions (Robolectric default display, density 1):
 * every row is 100 px tall and full width (320 px).
 */
class TapTestActivity : Activity() {
    lateinit var card: LinearLayout
    lateinit var cardLabel: TextView
    lateinit var pay: Button
    lateinit var input: EditText
    lateinit var password: TextView
    lateinit var masked: Button
    lateinit var disabled: Button
    lateinit var list: ListView
    var itemClicks = 0

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val root = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        card =
            LinearLayout(this).apply {
                id = android.R.id.button1
                isClickable = true
                contentDescription = "Pickup card"
                pathId("home.pickup")
            }
        cardLabel = TextView(this).apply { text = "Book pickup" }
        card.addView(cardLabel, ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROW))
        pay = Button(this).apply { text = "Pay now" }
        input = EditText(this).apply { setText("secret value") }
        password =
            TextView(this).apply {
                text = "hunter2"
                inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
                isClickable = true
            }
        masked = Button(this).apply { text = "Card 4111" }
        val maskedBox = FrameLayout(this).apply { pathMask() }
        maskedBox.addView(masked, ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROW))
        disabled =
            Button(this).apply {
                text = "Disabled"
                isEnabled = false
            }
        list =
            ListView(this).apply {
                adapter = ArrayAdapter(context, android.R.layout.simple_list_item_1, List(10) { "Row $it" })
                onItemClickListener = AdapterView.OnItemClickListener { _, _, _, _ -> itemClicks++ }
            }
        listOf(card, pay, input, password, maskedBox, disabled).forEach { root.addView(it, row()) }
        root.addView(list, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROW * 3))
        setContentView(root)
    }

    private fun row() = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ROW)

    /** Window y of the centre of row [index]. */
    fun rowCenterY(index: Int): Float {
        val location = IntArray(2)
        window.decorView.findViewById<View>(android.R.id.content).getLocationInWindow(location)
        return location[1] + index * ROW + ROW / 2f
    }

    companion object {
        const val ROW = 100
    }
}
