package com.ninjatap.observer;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.Reader;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;

final class ChatData {
    static final class Message {
        final String text, quote;
        final boolean mine;

        Message(String text, String quote, boolean mine) {
            this.text = text;
            this.quote = quote;
            this.mine = mine;
        }
    }

    static final class Room {
        final int id;
        final String name, icon;
        final List<Message> messages = new ArrayList<>();
        int unread;
        String time, draft = "", quote = "";

        Room(int id, String[] header) {
            this.id = id;
            name = header[0];
            icon = header[1];
            time = header[2];
            unread = Integer.parseInt(header[3]);
        }

        int latestMatch(String query) {
            if (query.isEmpty()) return -1;
            String key = query.toLowerCase(Locale.ROOT);
            for (int i = messages.size() - 1; i >= 0; i--) {
                if (messages.get(i).text.toLowerCase(Locale.ROOT).contains(key)) return i;
            }
            return -1;
        }

        boolean send(String text) {
            if (text.trim().isEmpty()) return false;
            messages.add(new Message(text.trim(), quote, true));
            draft = quote = "";
            time = "刚刚";
            if (!name.equals("文件传输助手")) {
                String reply = text.contains("点") || text.contains("时间") ? "时间没问题，咱们到时候见！"
                        : text.contains("谢谢") ? "不客气呀 😊"
                        : text.contains("？") || text.contains("?") ? "我确认一下，晚点告诉你～"
                        : "好呀，收到啦 👌";
                messages.add(new Message(reply, "", false));
            }
            return true;
        }
    }

    static List<Room> read(Reader source) throws IOException {
        List<Room> rooms = new ArrayList<>();
        try (BufferedReader reader = new BufferedReader(source)) {
            Room room = null;
            String line;
            while ((line = reader.readLine()) != null) {
                if (line.isEmpty()) continue;
                if (line.startsWith("#")) {
                    room = new Room(rooms.size(), line.substring(1).split("[|]"));
                    rooms.add(room);
                } else {
                    boolean mine = line.startsWith(">");
                    room.messages.add(new Message(mine ? line.substring(1) : line, "", mine));
                }
            }
        }
        return rooms;
    }
}
