package com.ninjatap.observer;

import android.annotation.SuppressLint;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.os.Bundle;
import android.text.InputFilter;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.View;
import android.view.accessibility.AccessibilityNodeInfo;
import android.view.inputmethod.EditorInfo;
import android.view.inputmethod.InputMethodManager;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import static android.view.ViewGroup.LayoutParams.MATCH_PARENT;
import static android.view.ViewGroup.LayoutParams.WRAP_CONTENT;

/** Local scenarios share the activity's observers. Never send editable labels to the journal. */
@SuppressLint({"ViewConstructor", "SetTextI18n"})
final class Scenes extends LinearLayout {
    static final int INK = 0xff1a282a, MUTED = 0xff637071, WHITE = 0xffffffff;
    private final ObserverActivity owner;
    final LinearLayout body;
    private final TextView footer;
    private LinearLayout records;
    private Runnable previous;
    private String page = "lab";
    private GestureRecorder recorder;
    private int gestures;
    Chat chat;
    Shop shop;

    Scenes(ObserverActivity owner) {
        super(owner);
        this.owner = owner;
        setOrientation(VERTICAL);
        setVisibility(GONE);
        body = column();
        body.setFocusableInTouchMode(true);
        addView(body, fill());
        footer = label("", 13, 0xffb7f6e5);
        footer.setGravity(Gravity.CENTER);
        footer.setBackgroundColor(0xff103338);
        action(footer, "查看记录", this::history);
        addView(footer, MATCH_PARENT, dp(48));
        chat = new Chat(this);
        shop = new Shop(this);
    }

    void start() {
        owner.log.page = records == null ? page : "history";
        recorder = new GestureRecorder(owner);
        gestures = 0;
        if (records != null) showRows();
    }

    void status(String shots) {
        String status = "本地模拟    ·    手势 " + gestures + "    ·    截屏 " + shots + "     记录  ›";
        if (!status.contentEquals(footer.getText())) footer.setText(status);
    }

    @Override public boolean dispatchTouchEvent(MotionEvent event) {
        // Observe once above all child controls, even if ScrollView takes over mid-drag.
        if (records == null) {
            int before = recorder.total;
            recorder.accept(event, owner.log.group);
            if (before != recorder.total) {
                gestures++;
                owner.render();
            }
        }
        return super.dispatchTouchEvent(event);
    }

    void screen(String id, String title, int color, Runnable back, View right) {
        hideKeyboard();
        previous = back;
        if (!id.equals(page)) recorder = new GestureRecorder(owner);
        page = id;
        owner.log.page = id;
        owner.log.add("page");
        owner.findViewById(R.id.lab).setVisibility(GONE);
        setVisibility(VISIBLE);
        body.removeAllViews();
        body.setBackgroundColor(color);
        body.addView(header(title, right));
    }

    void back() {
        owner.log.add("behavior", "action", "返回");
        if (records != null) {
            removeView(records);
            records = null;
            if (page.equals("lab")) {
                home();
            } else {
                body.setVisibility(VISIBLE);
                footer.setVisibility(VISIBLE);
                owner.log.page = page;
                owner.log.add("page");
                recorder = new GestureRecorder(owner);
            }
        } else {
            previous.run();
        }
    }

    void home() {
        hideKeyboard();
        body.removeAllViews();
        body.setVisibility(VISIBLE);
        footer.setVisibility(VISIBLE);
        page = "lab";
        owner.log.page = page;
        owner.log.add("page");
        owner.findViewById(R.id.lab).setVisibility(VISIBLE);
        setVisibility(GONE);
        owner.render();
    }

    private LinearLayout header(String title, View right) {
        LinearLayout bar = row();
        bar.setPadding(dp(4), dp(3), dp(4), dp(3));
        TextView left = button("‹  返回", INK, 0);
        if (records == null) observe(left, "返回");
        left.setOnClickListener(v -> back());
        bar.addView(left, dp(82), WRAP_CONTENT);
        TextView heading = bold(title, 18, INK);
        heading.setGravity(Gravity.CENTER);
        heading.setSingleLine();
        heading.setEllipsize(TextUtils.TruncateAt.END);
        bar.addView(heading, wide());
        bar.addView(right == null ? new View(owner) : right, dp(82), right == null ? 1 : WRAP_CONTENT);
        return bar;
    }

    void history() {
        hideKeyboard();
        owner.log.page = "history";
        owner.log.add("page");
        owner.findViewById(R.id.lab).setVisibility(GONE);
        setVisibility(VISIBLE);
        body.setVisibility(GONE);
        footer.setVisibility(GONE);
        records = column();
        addView(records, fill());
        showRows();
    }

    private void showRows() {
        records.removeAllViews();
        TextView reset = button("重置模拟", 0xffa13a25, 0);
        reset.setOnClickListener(v -> {
            chat = new Chat(this);
            shop = new Shop(this);
            owner.log.add("behavior", "action", "重置模拟");
            page = "lab";
            back();
        });
        records.addView(header("行为记录", reset));
        LinearLayout list = scroll(records);
        list.setPadding(dp(16), dp(8), dp(16), dp(12));
        list.addView(label("本次前台会话 · 最近 60 条，最新在前\n重置会清空对话和购物车，保留观测日志。", 13, MUTED));
        for (String line : owner.log.recent) {
            TextView event = label(line, 14, INK);
            event.setBackground(round(WHITE, 12));
            event.setPadding(dp(12), dp(10), dp(12), dp(10));
            list.addView(event, spaced(0, 0, 8));
        }
    }

    void behavior(String action, int value) {
        owner.log.add("behavior", "action", action, "value", value);
    }

    void behavior(String action, int item, int value) {
        owner.log.add("behavior", "action", action, "item", item, "value", value);
    }

    void action(View v, String name, Runnable task) {
        observe(v, name);
        v.setFocusable(true);
        v.setOnClickListener(view -> {
            owner.log.add("behavior", "action", name);
            task.run();
        });
    }

    void observe(View v, String name) {
        v.setTag(name);
        v.setAccessibilityDelegate(new AccessibilityDelegate() {
            @Override public void onInitializeAccessibilityNodeInfo(View host, AccessibilityNodeInfo info) {
                super.onInitializeAccessibilityNodeInfo(host, info);
                owner.signals.nodeInitialized();
            }

            @Override public boolean performAccessibilityAction(View host, int action, Bundle args) {
                if (action == AccessibilityNodeInfo.ACTION_CLICK
                        || action == AccessibilityNodeInfo.ACTION_LONG_CLICK
                        || action == AccessibilityNodeInfo.ACTION_SET_TEXT
                        || action == AccessibilityNodeInfo.ACTION_SCROLL_FORWARD
                        || action == AccessibilityNodeInfo.ACTION_SCROLL_BACKWARD) {
                    owner.log.add("semanticRequest", "target", name, "actionId", action);
                    if (action == AccessibilityNodeInfo.ACTION_CLICK) owner.signals.actions++;
                }
                return super.performAccessibilityAction(host, action, args);
            }
        });
    }

    LinearLayout search(String hint, String initial, java.util.function.Consumer<String> apply, int color) {
        LinearLayout bar = row();
        bar.setPadding(dp(12), dp(4), dp(12), dp(8));
        EditText input = editor(hint, "聚焦搜索框", 64, EditorInfo.IME_ACTION_SEARCH);
        input.setText(initial);
        input.setSelection(initial.length());
        bar.addView(input, wide());
        TextView submit = button("搜索", WHITE, color);
        Runnable search = () -> {
            String term = input.getText().toString().trim();
            behavior("搜索长度", term.codePointCount(0, term.length()));
            hideKeyboard();
            input.clearFocus();
            apply.accept(term);
        };
        action(submit, "搜索", search);
        input.setOnEditorActionListener((v, id, e) -> {
            if (id != EditorInfo.IME_ACTION_SEARCH) return false;
            search.run();
            return true;
        });
        LayoutParams params = new LayoutParams(dp(58), WRAP_CONTENT);
        params.leftMargin = dp(8);
        bar.addView(submit, params);
        return bar;
    }

    EditText editor(String hint, String name, int limit, int ime) {
        EditText input = new EditText(owner) {
            private boolean editing;

            @Override protected void onTextChanged(CharSequence s, int start, int before, int count) {
                super.onTextChanged(s, start, before, count);
                if (isAttachedToWindow() && !editing) {
                    editing = true;
                    owner.log.add("behavior", "action", "首次编辑");
                }
            }

            @Override public boolean onTextContextMenuItem(int id) {
                boolean handled = super.onTextContextMenuItem(id);
                if (id == android.R.id.paste || id == android.R.id.pasteAsPlainText) {
                    owner.log.add("behavior", "action", "菜单粘贴", "handled", handled);
                }
                return handled;
            }
        };
        input.setSaveEnabled(false);
        input.setImportantForAutofill(View.IMPORTANT_FOR_AUTOFILL_NO);
        input.setSingleLine();
        input.setFilters(new InputFilter[]{new InputFilter.LengthFilter(limit)});
        input.setImeOptions(ime | EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING);
        input.setHint(hint);
        input.setTextSize(16);
        input.setTextColor(INK);
        input.setHintTextColor(MUTED);
        input.setBackground(round(WHITE, 10));
        input.setPadding(dp(12), 0, dp(8), 0);
        input.setMinHeight(dp(46));
        observe(input, name);
        input.setOnFocusChangeListener((v, focused) -> {
            if (focused) owner.log.add("behavior", "action", name);
        });
        return input;
    }

    void hideKeyboard() {
        if (getWindowToken() != null) {
            owner.getSystemService(InputMethodManager.class).hideSoftInputFromWindow(getWindowToken(), 0);
        }
    }

    int dp(int size) { return Math.round(size * getResources().getDisplayMetrics().density); }

    LinearLayout column() {
        LinearLayout layout = new LinearLayout(owner);
        layout.setOrientation(VERTICAL);
        return layout;
    }

    LinearLayout row() {
        LinearLayout layout = new LinearLayout(owner);
        layout.setGravity(Gravity.CENTER_VERTICAL);
        return layout;
    }

    LinearLayout scroll(LinearLayout parent) {
        ScrollView scroll = new ScrollView(owner) {
            private int initialY;

            @Override public boolean dispatchTouchEvent(MotionEvent e) {
                if (e.getActionMasked() == MotionEvent.ACTION_DOWN) initialY = getScrollY();
                boolean handled = super.dispatchTouchEvent(e);
                if (e.getActionMasked() == MotionEvent.ACTION_UP && parent == body
                        && getScrollY() != initialY && isAttachedToWindow()) {
                    behavior("抬手时滚动位移 px", getScrollY() - initialY);
                }
                return handled;
            }
        };
        if (parent == body) observe(scroll, "滚动区");
        LinearLayout content = column();
        scroll.addView(content, MATCH_PARENT, WRAP_CONTENT);
        parent.addView(scroll, fill());
        return content;
    }

    GradientDrawable round(int color, int radius) {
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(color);
        bg.setCornerRadius(dp(radius));
        return bg;
    }

    TextView label(String text, int size, int color) {
        TextView v = new TextView(owner);
        v.setText(text);
        v.setTextSize(size);
        v.setTextColor(color);
        return v;
    }

    TextView bold(String text, int size, int color) {
        TextView v = label(text, size, color);
        v.setTypeface(Typeface.DEFAULT_BOLD);
        return v;
    }

    TextView button(String text, int color, int background) {
        TextView v = bold(text, 15, color);
        v.setBackground(round(background, 10));
        v.setGravity(Gravity.CENTER);
        v.setMinHeight(dp(46));
        return v;
    }

    LayoutParams wide() { return new LayoutParams(0, WRAP_CONTENT, 1); }
    LayoutParams fill() { return new LayoutParams(MATCH_PARENT, 0, 1); }

    LayoutParams spaced(int left, int right, int top) {
        LayoutParams params = new LayoutParams(MATCH_PARENT, WRAP_CONTENT);
        params.setMargins(dp(left), dp(top), dp(right), 0);
        return params;
    }
}
