package com.ninjatap.observer;

import org.junit.Test;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Paths;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

import static org.junit.Assert.*;

public class ScenesTest {
    private List<ChatData.Room> rooms() throws IOException {
        return ChatData.read(Files.newBufferedReader(Paths.get("src/main/assets/chats.txt")));
    }

    @Test public void everyFixtureHasEnoughHistoryAndValidUnreadCounts() throws IOException {
        List<ChatData.Room> rooms = rooms();
        Set<String> names = new HashSet<>();
        int count = 0;
        for (ChatData.Room room : rooms) {
            assertTrue(names.add(room.name));
            assertTrue(room.messages.size() >= 8);
            assertTrue(room.unread >= 0 && room.unread <= room.messages.size());
            count += room.messages.size();
        }
        assertTrue(rooms.size() >= 24);
        assertTrue(count >= 279);
    }

    @Test public void latestMatchIncludesTheRevisedMeetingPoint() throws IOException {
        ChatData.Room room = rooms().get(0);
        int pos = room.latestMatch("门");
        assertTrue(room.messages.get(pos).text.contains("青石公园西门"));
        assertTrue(pos > room.latestMatch("东门"));
        assertEquals(-1, room.latestMatch(""));
        assertEquals(-1, room.latestMatch("不存在的关键词"));
    }

    @Test public void quoteSurvivesBlankInputAndIsConsumedOnce() throws IOException {
        ChatData.Room room = rooms().get(0);
        int end = room.messages.size();
        room.quote = "西门";
        assertFalse(room.send("  "));
        assertEquals(end, room.messages.size());
        room.draft = " 收到 ";
        assertTrue(room.send(room.draft));
        assertEquals(end + 2, room.messages.size());
        assertEquals("西门", room.messages.get(end).quote);
        assertEquals("收到", room.messages.get(end).text);
        assertFalse(room.messages.get(end + 1).mine);
        assertTrue(room.draft.isEmpty());
        assertTrue(room.quote.isEmpty());
        assertEquals(end, rooms().get(0).messages.size());
    }

    @Test public void fileAssistantDoesNotAutoReply() throws IOException {
        ChatData.Room notes = rooms().stream().filter(r -> r.name.equals("文件传输助手")).findFirst().get();
        int end = notes.messages.size();
        assertTrue(notes.send("测试笔记"));
        assertEquals(end + 1, notes.messages.size());
        assertEquals(end, notes.latestMatch("笔记"));
        assertTrue(notes.latestMatch("nt-4826") >= 0);
    }

    @Test public void basketAdjustsDifferentProductsAndClearsAfterCheckout() {
        Basket basket = new Basket(89, 59);
        basket.change(0, 2);
        basket.change(1, 1);
        assertEquals(3, basket.count());
        assertEquals(237, basket.total());
        basket.change(1, -2);
        assertEquals(178, basket.total());
        basket.change(0, 100);
        assertEquals(99, basket.quantity(0));
        basket.clear();
        assertEquals(0, basket.count());
        assertEquals(0, basket.total());
    }
}
