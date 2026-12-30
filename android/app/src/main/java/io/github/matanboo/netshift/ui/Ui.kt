package io.github.matanboo.netshift.ui

import android.content.Context
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.Switch
import android.widget.TextView
import io.github.matanboo.netshift.R

object Ui {
    fun dp(ctx: Context, value: Int): Int = (value * ctx.resources.displayMetrics.density).toInt()

    fun card(ctx: Context): LinearLayout {
        return LinearLayout(ctx).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(ctx, 14), dp(ctx, 14), dp(ctx, 14), dp(ctx, 14))
            background = GradientDrawable().apply {
                cornerRadius = dp(ctx, 16).toFloat()
                setColor(Color.parseColor("#101826"))
                setStroke(dp(ctx, 1), Color.parseColor("#22FFFFFF"))
            }
            layoutParams = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                LinearLayout.LayoutParams.WRAP_CONTENT,
            ).apply { bottomMargin = dp(ctx, 10) }
        }
    }

    fun title(ctx: Context, text: String, size: Float = 16f): TextView {
        return TextView(ctx).apply {
            this.text = text
            setTextColor(Color.parseColor("#E8EEF4"))
            textSize = size
            paint.isFakeBoldText = true
        }
    }

    fun muted(ctx: Context, text: String): TextView {
        return TextView(ctx).apply {
            this.text = text
            setTextColor(Color.parseColor("#93A4B5"))
            textSize = 13f
        }
    }

    fun body(ctx: Context, text: String): TextView {
        return TextView(ctx).apply {
            this.text = text
            setTextColor(Color.parseColor("#E8EEF4"))
            textSize = 14f
        }
    }

    fun button(ctx: Context, text: String, accent: Boolean = false, onClick: () -> Unit): Button {
        return Button(ctx).apply {
            this.text = text
            isAllCaps = false
            setTextColor(Color.parseColor("#E8EEF4"))
            setBackgroundResource(if (accent) R.drawable.bg_button_accent else R.drawable.bg_button)
            setOnClickListener { onClick() }
            layoutParams = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                dp(ctx, 44),
            ).apply { topMargin = dp(ctx, 8) }
        }
    }

    fun rowButtons(ctx: Context, items: List<Pair<String, () -> Unit>>, selected: String? = null): LinearLayout {
        val row = LinearLayout(ctx).apply {
            orientation = LinearLayout.HORIZONTAL
            layoutParams = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                LinearLayout.LayoutParams.WRAP_CONTENT,
            ).apply { topMargin = dp(ctx, 8) }
        }
        items.forEachIndexed { index, (label, click) ->
            val btn = Button(ctx).apply {
                text = label
                isAllCaps = false
                setTextColor(Color.parseColor("#E8EEF4"))
                setBackgroundResource(if (selected != null && label.equals(selected, true)) R.drawable.bg_button_accent else R.drawable.bg_button)
                setOnClickListener { click() }
            }
            row.addView(
                btn,
                LinearLayout.LayoutParams(0, dp(ctx, 42), 1f).apply {
                    if (index > 0) marginStart = dp(ctx, 6)
                },
            )
        }
        return row
    }

    fun field(ctx: Context, value: String, hint: String = "", numeric: Boolean = false): EditText {
        return EditText(ctx).apply {
            setText(value)
            this.hint = hint
            setTextColor(Color.parseColor("#E8EEF4"))
            setHintTextColor(Color.parseColor("#93A4B5"))
            setBackgroundResource(R.drawable.bg_input)
            setPadding(dp(ctx, 12), dp(ctx, 10), dp(ctx, 12), dp(ctx, 10))
            textDirection = View.TEXT_DIRECTION_LTR
            inputType = if (numeric) InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL else InputType.TYPE_CLASS_TEXT
            layoutParams = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                LinearLayout.LayoutParams.WRAP_CONTENT,
            ).apply { topMargin = dp(ctx, 6) }
        }
    }

    fun area(ctx: Context, value: String, hint: String = ""): EditText {
        return field(ctx, value, hint).apply {
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
            minLines = 8
            gravity = Gravity.TOP or Gravity.START
            typeface = android.graphics.Typeface.MONOSPACE
        }
    }

    fun switch(ctx: Context, label: String, checked: Boolean, onChange: (Boolean) -> Unit): Switch {
        return Switch(ctx).apply {
            text = label
            isChecked = checked
            setTextColor(Color.parseColor("#E8EEF4"))
            setOnCheckedChangeListener { _, value -> onChange(value) }
            layoutParams = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                LinearLayout.LayoutParams.WRAP_CONTENT,
            ).apply { topMargin = dp(ctx, 8) }
        }
    }

    fun section(parent: LinearLayout, view: View) {
        parent.addView(view)
    }

    fun spacer(ctx: Context, h: Int = 8): View {
        return View(ctx).apply {
            layoutParams = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, dp(ctx, h))
        }
    }

    fun pill(ctx: Context, text: String, color: Int): TextView {
        return TextView(ctx).apply {
            this.text = text
            setTextColor(color)
            textSize = 13f
            gravity = Gravity.START
        }
    }

    fun menuRow(ctx: Context, title: String, subtitle: String, rtl: Boolean, onClick: () -> Unit): LinearLayout {
        val row = LinearLayout(ctx).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setPadding(dp(ctx, 14), dp(ctx, 14), dp(ctx, 14), dp(ctx, 14))
            background = GradientDrawable().apply {
                cornerRadius = dp(ctx, 16).toFloat()
                setColor(Color.parseColor("#101826"))
                setStroke(dp(ctx, 1), Color.parseColor("#22FFFFFF"))
            }
            isClickable = true
            isFocusable = true
            setOnClickListener { onClick() }
            layoutParams = LinearLayout.LayoutParams(
                LinearLayout.LayoutParams.MATCH_PARENT,
                LinearLayout.LayoutParams.WRAP_CONTENT,
            ).apply { bottomMargin = dp(ctx, 8) }
            minimumHeight = dp(ctx, 56)
        }
        val texts = LinearLayout(ctx).apply {
            orientation = LinearLayout.VERTICAL
            layoutParams = LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f)
        }
        texts.addView(title(ctx, title, 16f))
        if (subtitle.isNotBlank()) texts.addView(muted(ctx, subtitle))
        val chevron = TextView(ctx).apply {
            text = if (rtl) "‹" else "›"
            setTextColor(Color.parseColor("#93A4B5"))
            textSize = 22f
            setPadding(dp(ctx, 8), 0, dp(ctx, 4), 0)
        }
        row.addView(texts)
        row.addView(chevron)
        return row
    }

    fun searchHit(ctx: Context, title: String, path: String, rtl: Boolean, onClick: () -> Unit): LinearLayout {
        return menuRow(ctx, title, path, rtl, onClick)
    }
}
