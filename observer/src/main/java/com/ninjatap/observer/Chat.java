package com.ninjatap.observer;

import android.annotation.SuppressLint;
import android.text.Editable;
import android.text.TextUtils;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.view.inputmethod.EditorInfo;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import java.io.IOException;
import java.io.InputStreamReader;
import java.nio.charset.StandardCharsets;
import java.util.List;

import static android.view.ViewGroup.LayoutParams.WRAP_CONTENT;
import static com.ninjatap.observer.ChatData.*;
import static com.ninjatap.observer.Scenes.*;

@SuppressLint("SetTextI18n")
final class Chat {
    private static final int GREEN = 0xff078556, PAPER = 0xffededed;
    private static final int[] TINT = {0xffffe1cf, 0xffd4eee1, 0xffd2e9fa, 0xfff8ebbd, 0xffeee1fa};
    private final Scenes ui;
    private final List<Room> rooms;
    private String query = "";
    private int offset;

    Chat(Scenes ui) {
        this.ui = ui;
        try {
            rooms = ChatData.read(new InputStreamReader(ui.getContext().getAssets().open("chats.txt"),
                    StandardCharsets.UTF_8));
        } catch (IOException e) {
            throw new IllegalStateException(e);
        }
    }

    private TextView avatar(String emoji, int color) {
        TextView icon = ui.label(emoji, 24, INK);
        icon.setGravity(Gravity.CENTER);
        icon.setBackground(ui.round(color, 9));
        icon.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        return icon;
    }

    void inbox() {
        int unread = 0;
        for (Room room : rooms) unread += room.unread;
        ui.screen("inbox", unread > 0 ? "消息 (" + unread + ")" : "消息", PAPER, ui::home, null);
        ui.body.addView(ui.search("搜索联系人或聊天记录", query, term -> {
            query = term;
            offset = 0;
            inbox();
        }, GREEN));
        LinearLayout list = ui.scroll(ui.body);
        list.setBackgroundColor(WHITE);
        ScrollView scroll = (ScrollView) list.getParent();
        if (!query.isEmpty()) {
            TextView clear = ui.button("清除搜索，查看全部会话", GREEN, WHITE);
            ui.action(clear, "清除搜索", () -> {
                query = "";
                offset = 0;
                inbox();
            });
            list.addView(clear);
        }
        int matches = 0;
        for (Room room : rooms) {
            int index = room.latestMatch(query);
            if (index < 0 && !room.name.contains(query)) continue;
            matches++;
            LinearLayout line = ui.row();
            line.setPadding(ui.dp(14), ui.dp(12), ui.dp(14), ui.dp(12));
            line.addView(avatar(room.icon, TINT[room.id % TINT.length]), ui.dp(50), ui.dp(50));
            LinearLayout info = ui.column();
            info.setPadding(ui.dp(12), 0, ui.dp(8), 0);
            info.addView(ui.bold(room.name, 16, INK));
            String last = room.messages.get(room.messages.size() - 1).text;
            String preview = index >= 0 ? room.messages.get(index).text
                    : room.draft.isEmpty() ? last : "[草稿] " + room.draft;
            TextView text = ui.label(preview, 14, index >= 0 ? GREEN : MUTED);
            text.setSingleLine();
            text.setEllipsize(TextUtils.TruncateAt.END);
            info.addView(text);
            line.addView(info, ui.wide());
            LinearLayout right = ui.column();
            right.setGravity(Gravity.END);
            right.addView(ui.label(room.time, 12, MUTED), WRAP_CONTENT, WRAP_CONTENT);
            if (room.unread != 0) {
                TextView badge = ui.bold(String.valueOf(room.unread), 12, WHITE);
                badge.setGravity(Gravity.CENTER);
                badge.setBackground(ui.round(0xffe54943, 12));
                right.addView(badge, ui.dp(20), ui.dp(20));
            }
            line.addView(right, WRAP_CONTENT, WRAP_CONTENT);
            ui.action(line, "打开会话 · " + room.name, () -> {
                offset = scroll.getScrollY();
                if (index >= 0) ui.behavior("定位消息", room.id, index);
                room.unread = 0;
                thread(room, index);
            });
            list.addView(line);
            View separator = new View(ui.getContext());
            separator.setBackgroundColor(PAPER);
            list.addView(separator, -1, 1);
        }
        TextView count = ui.label(matches == 0 ? "没有找到相关会话" : matches + " 个会话", 14, MUTED);
        count.setGravity(Gravity.CENTER);
        count.setMinHeight(ui.dp(56));
        list.addView(count);
        if (!query.isEmpty()) ui.behavior("匹配会话数", matches);
        scroll.post(() -> scroll.scrollTo(0, offset));
    }

    private void thread(Room room, int match) {
        ui.screen("chat", room.name, PAPER, this::inbox, null);
        LinearLayout list = ui.scroll(ui.body);
        ScrollView scroll = (ScrollView) list.getParent();
        TextView date = ui.label(room.time + "   ·   长按消息可引用", 12, MUTED);
        date.setGravity(Gravity.CENTER);
        list.addView(date, ui.spaced(0, 0, 8));
        TextView quote = ui.label("", 13, MUTED);
        quote.setSingleLine();
        quote.setEllipsize(TextUtils.TruncateAt.END);
        quote.setPadding(ui.dp(8), ui.dp(6), ui.dp(8), ui.dp(6));
        quote.setBackground(ui.round(0xffdfe5e4, 6));
        Runnable displayQuote = () -> {
            quote.setText("取消引用  ×    " + room.quote);
            quote.setVisibility(room.quote.isEmpty() ? View.GONE : View.VISIBLE);
        };
        ui.action(quote, "取消引用", () -> {
            room.quote = "";
            displayQuote.run();
        });
        displayQuote.run();
        for (int i = 0; i < room.messages.size(); i++) {
            Message m = room.messages.get(i);
            LinearLayout line = ui.row();
            line.setGravity(Gravity.TOP | (m.mine ? Gravity.END : Gravity.START));
            boolean group = !m.mine && room.name.endsWith(")") && m.text.contains("：");
            String author = group ? m.text.substring(0, m.text.indexOf('：')) : "";
            TextView face = m.mine ? avatar("🐼", 0xffcbe8de) : group
                    ? avatar(author.substring(0, 1), TINT[Math.floorMod(author.hashCode(), TINT.length)])
                    : avatar(room.icon, TINT[room.id % TINT.length]);
            if (!m.mine) line.addView(face, ui.dp(38), ui.dp(38));
            TextView bubble = ui.label(m.quote.isEmpty() ? m.text : "「" + m.quote + "」\n" + m.text, 16, INK);
            bubble.setMaxWidth(Math.min(ui.dp(260), ui.getResources().getDisplayMetrics().widthPixels * 2 / 3));
            bubble.setPadding(ui.dp(12), ui.dp(9), ui.dp(12), ui.dp(9));
            bubble.setBackground(ui.round(i == match ? 0xffffe69d : m.mine ? 0xff9be96d : WHITE, 9));
            ui.observe(bubble, "消息气泡");
            int position = i;
            bubble.setOnLongClickListener(v -> {
                room.quote = m.text;
                displayQuote.run();
                ui.behavior("引用消息", room.id, position);
                return true;
            });
            LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(WRAP_CONTENT, WRAP_CONTENT);
            params.setMargins(ui.dp(8), 0, ui.dp(8), 0);
            if (group) {
                LinearLayout entry = ui.column();
                entry.addView(ui.label(author, 12, MUTED));
                bubble.setText(m.text.substring(author.length() + 1));
                entry.addView(bubble, WRAP_CONTENT, WRAP_CONTENT);
                line.addView(entry, params);
            } else {
                line.addView(bubble, params);
            }
            if (m.mine) line.addView(face, ui.dp(38), ui.dp(38));
            list.addView(line, ui.spaced(12, 12, 14));
        }
        list.setPadding(0, 0, 0, ui.dp(14));
        ui.body.addView(quote, ui.spaced(12, 12, 4));
        EditText input = ui.editor("输入消息", "聚焦消息框", 500, EditorInfo.IME_ACTION_SEND);
        input.setText(room.draft);
        input.setSelection(room.draft.length());
        input.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            @Override public void onTextChanged(CharSequence s, int start, int before, int count) {}
            @Override public void afterTextChanged(Editable s) { room.draft = s.toString(); }
        });
        LinearLayout replies = ui.row();
        for (String reply : new String[]{"好的，收到", "几点见？", "谢谢你 😊"}) {
            TextView chip = ui.button(reply, GREEN, 0);
            ui.action(chip, "选择快捷回复", () -> {
                input.setText(reply);
                input.setSelection(reply.length());
            });
            replies.addView(chip, ui.wide());
        }
        ui.body.addView(replies);
        LinearLayout composer = ui.row();
        composer.setBackgroundColor(0xfff8f8f8);
        composer.setPadding(ui.dp(10), ui.dp(7), ui.dp(10), ui.dp(7));
        composer.addView(input, ui.wide());
        TextView send = ui.button("发送", WHITE, GREEN);
        Runnable deliver = () -> {
            String message = room.draft.trim();
            if (!room.send(room.draft)) {
                input.setError("请先输入消息");
                return;
            }
            ui.behavior("发送字数", room.id, message.codePointCount(0, message.length()));
            rooms.remove(room);
            rooms.add(0, room);
            offset = 0;
            thread(room, -1);
        };
        ui.action(send, "点击发送", deliver);
        input.setOnEditorActionListener((v, id, event) -> {
            if (id != EditorInfo.IME_ACTION_SEND) return false;
            deliver.run();
            return true;
        });
        LinearLayout.LayoutParams sendSize = new LinearLayout.LayoutParams(ui.dp(64), WRAP_CONTENT);
        sendSize.leftMargin = ui.dp(8);
        composer.addView(send, sendSize);
        ui.body.addView(composer);
        scroll.post(() -> scroll.scrollTo(0, match < 0 ? list.getHeight()
                : list.getChildAt(match + 1).getTop() - ui.dp(16)));
    }
}
