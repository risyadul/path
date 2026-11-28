package com.risyadul.path.sample

import android.app.Activity
import android.os.Bundle
import android.widget.ArrayAdapter
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ListView
import com.risyadul.path.Path

class MainActivity : Activity() {
    private var detailViews = 0

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val actions =
            LinearLayout(this).apply {
                orientation = LinearLayout.HORIZONTAL
                addButton(R.string.sample_opt_in) { Path.optIn() }
                addButton(R.string.sample_track) { Path.track("Sample Button Tapped", mapOf("button" to "track")) }
                addButton(R.string.sample_screen) {
                    detailViews++
                    Path.screen("Sample Detail", mapOf("visit" to detailViews))
                }
                addButton(R.string.sample_flush) { Path.flush() }
                addButton(R.string.sample_opt_out) { Path.optOut() }
            }
        val rows = List(ROW_COUNT) { getString(R.string.sample_row, it + 1) }
        val list =
            ListView(this).apply {
                id = R.id.sample_list
                adapter = ArrayAdapter(this@MainActivity, android.R.layout.simple_list_item_1, rows)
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

    override fun onResume() {
        super.onResume()
        Path.screen("Sample Home")
    }

    private fun LinearLayout.addButton(
        label: Int,
        onClick: () -> Unit,
    ) {
        val button = Button(context)
        button.setText(label)
        button.setOnClickListener { onClick() }
        addView(button, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
    }

    private companion object {
        const val ROW_COUNT = 60
    }
}
