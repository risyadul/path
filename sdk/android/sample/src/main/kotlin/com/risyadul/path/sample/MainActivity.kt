package com.risyadul.path.sample

import android.app.Activity
import android.os.Bundle
import android.widget.ArrayAdapter
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ListView
import com.risyadul.path.Path
import com.risyadul.path.autocapture.PathScreen
import com.risyadul.path.autocapture.pathId

/** Taps and the "Sample Home" screen are recorded by path-autocapture; buttons call the API directly. */
@PathScreen("Sample Home")
class MainActivity : Activity() {
    private var detailViews = 0

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val actions =
            LinearLayout(this).apply {
                orientation = LinearLayout.HORIZONTAL
                addButton(R.string.sample_opt_in, "sample.opt_in") { Path.optIn() }
                addButton(R.string.sample_track, "sample.track") {
                    Path.track("Sample Button Tapped", mapOf("button" to "track"))
                }
                addButton(R.string.sample_screen, "sample.screen") {
                    detailViews++
                    Path.screen("Sample Detail", mapOf("visit" to detailViews))
                }
                addButton(R.string.sample_flush, "sample.flush") { Path.flush() }
                addButton(R.string.sample_opt_out, "sample.opt_out") { Path.optOut() }
            }
        val rows = List(ROW_COUNT) { getString(R.string.sample_row, it + 1) }
        val list =
            ListView(this).apply {
                id = R.id.sample_list
                adapter = ArrayAdapter(this@MainActivity, android.R.layout.simple_list_item_1, rows)
                setOnItemClickListener { _, _, position, _ ->
                    Path.track("Sample Row Opened", mapOf("row" to position + 1))
                }
            }
        val root =
            LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                addView(
                    actions,
                    LinearLayout.LayoutParams(
                        LinearLayout.LayoutParams.MATCH_PARENT,
                        LinearLayout.LayoutParams.WRAP_CONTENT,
                    ),
                )
                addView(list, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f))
            }
        setContentView(root)
    }

    private fun LinearLayout.addButton(
        label: Int,
        elementId: String,
        onClick: () -> Unit,
    ) {
        val button = Button(context)
        button.setText(label)
        button.pathId(elementId)
        button.setOnClickListener { onClick() }
        addView(button, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
    }

    private companion object {
        const val ROW_COUNT = 60
    }
}
