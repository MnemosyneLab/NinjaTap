package com.ninjatap.observer;

import java.util.Arrays;

/** Prices are whole yuan. The local checkout has no payment or network integration. */
final class Basket {
    private final int[] quantities, prices;

    Basket(int... prices) {
        this.prices = prices.clone();
        quantities = new int[prices.length];
    }

    int quantity(int id) { return quantities[id]; }

    void change(int id, int delta) {
        quantities[id] = Math.max(0, Math.min(99, quantities[id] + delta));
    }

    int count() {
        return Arrays.stream(quantities).sum();
    }

    int total() {
        int sum = 0;
        for (int i = 0; i < prices.length; i++) sum += prices[i] * quantities[i];
        return sum;
    }

    void clear() { Arrays.fill(quantities, 0); }
}
