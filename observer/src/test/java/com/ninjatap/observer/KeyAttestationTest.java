package com.ninjatap.observer;

import org.junit.Test;

import java.io.ByteArrayOutputStream;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertNull;

public class KeyAttestationTest {
    private static byte[] der(int tag, byte[] content) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        out.write(tag);
        writeLength(out, content.length);
        out.write(content, 0, content.length);
        return out.toByteArray();
    }

    private static byte[] derContextHigh(int tagNumber, byte[] content) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        out.write(0xBF); // context-specific constructed high-tag
        // Base-128 big-endian for 704..706 (fits in 2 bytes)
        out.write(0x80 | ((tagNumber >> 7) & 0x7F));
        out.write(tagNumber & 0x7F);
        writeLength(out, content.length);
        out.write(content, 0, content.length);
        return out.toByteArray();
    }

    private static void writeLength(ByteArrayOutputStream out, int len) {
        if (len < 128) {
            out.write(len);
        } else {
            out.write(0x81);
            out.write(len);
        }
    }

    private static byte[] concat(byte[]... parts) {
        ByteArrayOutputStream out = new ByteArrayOutputStream();
        for (byte[] p : parts) out.write(p, 0, p.length);
        return out.toByteArray();
    }

    private static byte[] intBytes(int v) {
        if (v < 128) return new byte[]{(byte) v};
        if (v < 32768) return new byte[]{(byte) (v >> 8), (byte) v};
        return new byte[]{(byte) (v >> 16), (byte) (v >> 8), (byte) v};
    }

    private static byte[] buildKeyDescription(int attLevel, int kmLevel, boolean locked,
                                              int bootState, int osVer, int patch) {
        byte[] rot = der(0x30, concat(
                der(0x04, new byte[]{1, 2, 3, 4}),
                der(0x01, new byte[]{(byte) (locked ? 0xFF : 0x00)}),
                der(0x0A, new byte[]{(byte) bootState})
        ));
        byte[] teeList = der(0x30, concat(
                derContextHigh(704, rot),
                derContextHigh(705, der(0x02, intBytes(osVer))),
                derContextHigh(706, der(0x02, intBytes(patch)))
        ));
        byte[] keyDesc = der(0x30, concat(
                der(0x02, intBytes(4)),
                der(0x0A, new byte[]{(byte) attLevel}),
                der(0x02, intBytes(41)),
                der(0x0A, new byte[]{(byte) kmLevel}),
                der(0x04, new byte[]{9, 9}),
                der(0x04, new byte[]{}),
                der(0x30, new byte[]{}),
                teeList
        ));
        return der(0x04, keyDesc);
    }

    @Test public void parsesUnlockedUnverifiedTeeAttestation() {
        byte[] ext = buildKeyDescription(1, 1, false, 2, 160000, 202612);
        KeyAttestation.Result res = new KeyAttestation.Result();
        KeyAttestation.parseExtensionValue(ext, res);
        assertEquals("ok", res.status);
        assertEquals("tee", res.attestationLevel);
        assertEquals("tee", res.keymasterLevel);
        assertEquals(Boolean.FALSE, res.deviceLocked);
        assertEquals("unverified", res.verifiedBootState);
        assertEquals(Integer.valueOf(160000), res.osVersion);
        assertEquals(Integer.valueOf(202612), res.osPatchLevel);
    }

    @Test public void parsesLockedVerifiedStrongBoxAttestation() {
        byte[] ext = buildKeyDescription(2, 2, true, 0, 150000, 202506);
        KeyAttestation.Result res = new KeyAttestation.Result();
        KeyAttestation.parseExtensionValue(ext, res);
        assertEquals("ok", res.status);
        assertEquals("strongbox", res.attestationLevel);
        assertEquals(Boolean.TRUE, res.deviceLocked);
        assertEquals("verified", res.verifiedBootState);
    }

    @Test public void rejectsMalformedDerCleanly() {
        KeyAttestation.Result res = new KeyAttestation.Result();
        KeyAttestation.parseExtensionValue(new byte[]{0x05, 0x00}, res);
        assertEquals("malformed", res.status);
        assertNull(res.deviceLocked);
    }
}
