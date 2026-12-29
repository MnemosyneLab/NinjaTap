package com.ninjatap.observer;

import android.annotation.SuppressLint;
import android.graphics.drawable.GradientDrawable;
import android.view.Gravity;
import android.view.View;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import java.util.Arrays;

import static android.view.ViewGroup.LayoutParams.*;
import static com.ninjatap.observer.Scenes.*;

final class Shop {
    private static final int ORANGE = 0xffd94b0c, PAPER = 0xfff6f5f3;
    private static final String[] TABS = {"推荐", "数码", "居家", "出行"};
    private record Product(String name, String description, int category, int price, int art, int tint) {}
    private static final Product[] ITEMS = {
        new Product("云朵无线耳机", "奶油白 · 头戴降噪", 1, 269, R.drawable.headphones, 0xffffe1c8),
        new Product("松塔露营灯", "森林绿 · 三档调光", 3, 89, R.drawable.lantern, 0xffd5eee4),
        new Product("日落陶瓷杯", "珊瑚橘 · 350 mL", 2, 39, R.drawable.mug, 0xffffdbd1),
        new Product("拾光口袋相机", "复古银 · 含收纳袋", 1, 499, R.drawable.camera, 0xffd7e8fa),
        new Product("山谷帆布包", "原木色 · 可放 A4", 3, 59, R.drawable.tote, 0xfff4dfb9),
        new Product("晨雾静音闹钟", "香芋紫 · 柔光夜灯", 2, 69, R.drawable.clock, 0xffebe0f7),
        new Product("橘子蓝牙音箱", "暖阳橙 · 便携提手", 1, 129, R.drawable.speaker, 0xffffe6b4),
        new Product("潮汐运动水壶", "海盐蓝 · 600 mL", 3, 45, R.drawable.bottle, 0xffd3edf5)
    };

    private final Scenes ui;
    private final Basket basket = new Basket(Arrays.stream(ITEMS).mapToInt(Product::price).toArray());
    private String query = "";
    private int category, offset;

    Shop(Scenes ui) { this.ui = ui; }

    private TextView cartButton() {
        TextView cart = ui.button("购物车 " + basket.count(), ORANGE, 0);
        ui.action(cart, "查看购物车", this::cart);
        return cart;
    }

    private ImageView art(Product item) {
        ImageView image = new ImageView(ui.getContext());
        image.setImageResource(item.art);
        image.setBackground(new GradientDrawable(GradientDrawable.Orientation.TL_BR,
                new int[]{item.tint, 0xfffffcf6}));
        return image;
    }

    void catalog() {
        ui.screen("shop", "小集市", PAPER, ui::home, cartButton());
        ui.body.addView(ui.search("搜索商品、颜色", query, term -> {
            query = term;
            category = offset = 0;
            catalog();
        }, ORANGE));
        LinearLayout tabs = ui.row();
        for (int i = 0; i < TABS.length; i++) {
            int tab = i;
            TextView v = ui.button(TABS[i], i == category ? ORANGE : MUTED,
                    i == category ? 0xffffe5d5 : 0);
            ui.action(v, "分类 · " + TABS[i], () -> {
                category = tab;
                query = "";
                offset = 0;
                catalog();
            });
            tabs.addView(v, ui.wide());
        }
        ui.body.addView(tabs, ui.spaced(12, 12, 0));
        LinearLayout grid = ui.scroll(ui.body);
        grid.setPadding(ui.dp(7), 0, ui.dp(7), ui.dp(12));
        ScrollView scroll = (ScrollView) grid.getParent();
        LinearLayout line = null;
        int count = 0;
        for (int i = 0; i < ITEMS.length; i++) {
            Product item = ITEMS[i];
            if (category != 0 && category != item.category) continue;
            if (!item.name.contains(query) && !item.description.contains(query)) continue;
            if (count++ % 2 == 0) {
                line = ui.row();
                line.setGravity(Gravity.TOP);
                grid.addView(line, ui.spaced(0, 0, 10));
            }
            int id = i;
            LinearLayout card = ui.column();
            card.setBackground(ui.round(WHITE, 14));
            card.setClipToOutline(true);
            card.addView(art(item), MATCH_PARENT, ui.dp(134));
            card.addView(ui.bold(item.name, 16, INK), ui.spaced(10, 6, 9));
            card.addView(ui.label(item.description, 12, MUTED), ui.spaced(10, 6, 2));
            TextView price = ui.bold("¥ " + item.price, 19, ORANGE);
            price.setPadding(ui.dp(10), ui.dp(4), 0, ui.dp(9));
            card.addView(price);
            ui.action(card, "查看商品 · " + item.name, () -> {
                offset = scroll.getScrollY();
                details(id);
            });
            LinearLayout.LayoutParams params = ui.wide();
            params.setMargins(ui.dp(5), 0, ui.dp(5), 0);
            line.addView(card, params);
        }
        if (!query.isEmpty()) ui.behavior("匹配商品数", count);
        if (count % 2 == 1) line.addView(new View(ui.getContext()), ui.wide());
        if (count == 0) {
            TextView clear = ui.button("暂无匹配商品，查看全部", ORANGE, WHITE);
            ui.action(clear, "清除商品搜索", () -> {
                query = "";
                catalog();
            });
            grid.addView(clear, ui.spaced(6, 6, 24));
        }
        scroll.post(() -> scroll.scrollTo(0, offset));
    }

    @SuppressLint("SetTextI18n")
    private void details(int id) {
        Product item = ITEMS[id];
        TextView cartLink = cartButton();
        ui.screen("product", "商品详情", PAPER, this::catalog, cartLink);
        LinearLayout panel = ui.scroll(ui.body);
        panel.setBackgroundColor(WHITE);
        panel.addView(art(item), MATCH_PARENT, ui.dp(274));
        panel.addView(ui.bold("¥ " + item.price, 30, ORANGE), ui.spaced(18, 18, 18));
        panel.addView(ui.bold(item.name, 22, INK), ui.spaced(18, 18, 6));
        panel.addView(ui.label(item.description, 16, MUTED), ui.spaced(18, 18, 8));
        panel.addView(ui.label("模拟包邮     ·     仅供测试，不会发货", 14, MUTED), ui.spaced(18, 18, 24));
        LinearLayout bar = ui.row();
        bar.setPadding(ui.dp(14), ui.dp(10), ui.dp(14), ui.dp(10));
        TextView add = ui.button("加入购物车", 0xff813a00, 0xffffdc96);
        TextView buy = ui.button("去结算", WHITE, ORANGE);
        ui.action(add, "加入购物车", () -> {
            adjust(id, 1);
            add.setText("已加购 × " + basket.quantity(id));
            cartLink.setText("购物车 " + basket.count());
        });
        ui.action(buy, "去结算", () -> {
            if (basket.quantity(id) == 0) adjust(id, 1);
            cart();
        });
        bar.addView(add, ui.wide());
        bar.addView(new View(ui.getContext()), ui.dp(8), 1);
        bar.addView(buy, ui.wide());
        ui.body.addView(bar);
    }

    private void adjust(int id, int delta) {
        basket.change(id, delta);
        ui.behavior("购物车数量 · " + ITEMS[id].name, id, basket.quantity(id));
    }

    private void cart() {
        ui.screen("cart", "购物车 (" + basket.count() + ")", PAPER, this::catalog, null);
        LinearLayout list = ui.scroll(ui.body);
        if (basket.count() == 0) {
            TextView shop = ui.button("购物车空空的，去逛逛", ORANGE, WHITE);
            ui.action(shop, "继续购物", this::catalog);
            list.addView(shop, ui.spaced(14, 14, 36));
            return;
        }
        for (int i = 0; i < ITEMS.length; i++) {
            if (basket.quantity(i) == 0) continue;
            int id = i;
            Product item = ITEMS[i];
            LinearLayout row = ui.row();
            row.setBackground(ui.round(WHITE, 14));
            row.setPadding(ui.dp(10), ui.dp(12), ui.dp(10), ui.dp(12));
            row.addView(art(item), ui.dp(84), ui.dp(86));
            LinearLayout info = ui.column();
            info.setPadding(ui.dp(12), 0, 0, 0);
            info.addView(ui.bold(item.name, 17, INK));
            info.addView(ui.label(item.description, 13, MUTED));
            LinearLayout controls = ui.row();
            controls.addView(ui.bold("¥" + item.price, 16, ORANGE), ui.wide());
            TextView minus = ui.button(basket.quantity(i) == 1 ? "移除" : "−", MUTED, PAPER);
            TextView plus = ui.button("＋", INK, PAPER);
            ui.action(minus, "减少数量", () -> { adjust(id, -1); cart(); });
            ui.action(plus, "增加数量", () -> { adjust(id, 1); cart(); });
            controls.addView(minus, ui.dp(46), WRAP_CONTENT);
            controls.addView(ui.button(String.valueOf(basket.quantity(i)), INK, WHITE), ui.dp(32), WRAP_CONTENT);
            controls.addView(plus, ui.dp(46), WRAP_CONTENT);
            info.addView(controls, ui.spaced(0, 0, 6));
            row.addView(info, ui.wide());
            list.addView(row, ui.spaced(12, 12, 12));
        }
        LinearLayout bar = ui.row();
        bar.setPadding(ui.dp(16), ui.dp(10), ui.dp(16), ui.dp(10));
        bar.addView(ui.bold("合计  ¥" + basket.total(), 19, ORANGE), ui.wide());
        TextView checkout = ui.button("模拟结算", WHITE, ORANGE);
        ui.action(checkout, "模拟结算", this::receipt);
        bar.addView(checkout, ui.dp(120), WRAP_CONTENT);
        ui.body.addView(bar);
    }

    private void receipt() {
        int count = basket.count(), total = basket.total();
        ui.behavior("模拟结算件数", count);
        ui.behavior("模拟结算金额", total);
        basket.clear();
        ui.screen("receipt", "模拟订单", PAPER, this::catalog, null);
        LinearLayout list = ui.scroll(ui.body);
        TextView summary = ui.bold("✓  模拟下单成功\n\n" + count + " 件商品   ¥" + total, 22, INK);
        summary.setGravity(Gravity.CENTER);
        list.addView(summary, ui.spaced(0, 0, 72));
        TextView notice = ui.label("仅本机演练，未付款、未发货", 15, MUTED);
        notice.setGravity(Gravity.CENTER);
        list.addView(notice, ui.spaced(0, 0, 14));
        TextView again = ui.button("继续逛逛", WHITE, ORANGE);
        ui.action(again, "继续购物", this::catalog);
        list.addView(again, ui.spaced(36, 36, 36));
    }
}
