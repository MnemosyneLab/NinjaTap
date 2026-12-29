package com.ninjatap.observer;

import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;

import java.security.KeyPairGenerator;
import java.security.KeyStore;
import java.security.SecureRandom;
import java.security.cert.Certificate;
import java.security.cert.X509Certificate;
import java.security.spec.ECGenParameterSpec;
import java.util.LinkedHashMap;
import java.util.Map;

/**
 * Hardware-backed Android Keystore Key Attestation probe.
 * Uses only public KeyStore APIs (zero permissions, zero network) to inspect
 * TEE/StrongBox-signed RootOfTrust (bootloader lock & verified boot state).
 */
final class KeyAttestation {
    static final String EXTENSION_OID = "1.3.6.1.4.1.11129.2.1.17";
    private static final String ALIAS = "ninjatap_observer_attest_ephemeral";

    static final class Result {
        String status = "unsupported";
        int chainLength;
        String attestationLevel = "unknown";
        String keymasterLevel = "unknown";
        Boolean deviceLocked;
        String verifiedBootState = "unknown";
        Integer osVersion;
        Integer osPatchLevel;
        String rootSubject = "";
        String error = "";

        Map<String, Object> toMap() {
            Map<String, Object> m = new LinkedHashMap<>();
            m.put("status", status);
            m.put("chainLength", chainLength);
            m.put("attestationLevel", attestationLevel);
            m.put("keymasterLevel", keymasterLevel);
            m.put("deviceLocked", deviceLocked);
            m.put("verifiedBootState", verifiedBootState);
            m.put("osVersion", osVersion);
            m.put("osPatchLevel", osPatchLevel);
            if (!rootSubject.isEmpty()) m.put("rootSubject", rootSubject);
            if (!error.isEmpty()) m.put("error", error);
            return m;
        }
    }

    static Result probe() {
        Result res = new Result();
        KeyStore ks = null;
        try {
            ks = KeyStore.getInstance("AndroidKeyStore");
            ks.load(null);
            if (ks.containsAlias(ALIAS)) ks.deleteEntry(ALIAS);

            byte[] challenge = new byte[16];
            new SecureRandom().nextBytes(challenge);
            KeyPairGenerator kpg = KeyPairGenerator.getInstance(
                    KeyProperties.KEY_ALGORITHM_EC, "AndroidKeyStore");
            KeyGenParameterSpec spec = new KeyGenParameterSpec.Builder(
                    ALIAS, KeyProperties.PURPOSE_SIGN)
                    .setAlgorithmParameterSpec(new ECGenParameterSpec("secp256r1"))
                    .setDigests(KeyProperties.DIGEST_SHA256)
                    .setAttestationChallenge(challenge)
                    .build();
            kpg.initialize(spec);
            kpg.generateKeyPair();

            Certificate[] chain = ks.getCertificateChain(ALIAS);
            if (chain == null || chain.length == 0) {
                res.status = "noChain";
                return res;
            }
            res.chainLength = chain.length;
            if (chain[chain.length - 1] instanceof X509Certificate root) {
                res.rootSubject = root.getSubjectX500Principal().getName();
            }
            if (!(chain[0] instanceof X509Certificate leaf)) {
                res.status = "noX509";
                return res;
            }
            byte[] ext = leaf.getExtensionValue(EXTENSION_OID);
            if (ext == null) {
                res.status = "noExtension";
                return res;
            }
            parseExtensionValue(ext, res);
        } catch (Throwable t) {
            res.status = "error";
            res.error = t.getClass().getSimpleName() + (t.getMessage() != null ? ": " + truncate(t.getMessage()) : "");
        } finally {
            if (ks != null) {
                try {
                    if (ks.containsAlias(ALIAS)) ks.deleteEntry(ALIAS);
                } catch (Throwable ignored) {
                }
            }
        }
        return res;
    }

    /** Parse the DER-encoded OCTET STRING returned by X509Certificate.getExtensionValue(). */
    static void parseExtensionValue(byte[] derOctetString, Result out) {
        DerReader outer = new DerReader(derOctetString, 0, derOctetString.length);
        DerElement octets = outer.next();
        if (octets == null || octets.tag != 0x04) {
            out.status = "malformed";
            return;
        }
        parseKeyDescription(octets.data, octets.offset, octets.length, out);
    }

    /** Parse KeyDescription SEQUENCE directly (exposed for unit tests). */
    static void parseKeyDescription(byte[] data, int offset, int length, Result out) {
        DerReader rootReader = new DerReader(data, offset, length);
        DerElement seq = rootReader.next();
        if (seq == null || seq.tag != 0x30) {
            out.status = "malformed";
            return;
        }
        DerReader fields = new DerReader(seq.data, seq.offset, seq.length);
        DerElement attVer = fields.next();       // [0] attestationVersion
        DerElement attLevel = fields.next();     // [1] attestationSecurityLevel
        DerElement kmVer = fields.next();        // [2] keymasterVersion
        DerElement kmLevel = fields.next();      // [3] keymasterSecurityLevel
        fields.next();                           // [4] attestationChallenge
        fields.next();                           // [5] uniqueId
        DerElement swList = fields.next();       // [6] softwareEnforced
        DerElement teeList = fields.next();      // [7] teeEnforced

        if (attVer == null || attLevel == null || kmVer == null || kmLevel == null) {
            out.status = "malformed";
            return;
        }
        out.attestationLevel = securityLevelName(readInt(attLevel));
        out.keymasterLevel = securityLevelName(readInt(kmLevel));
        if (swList != null && swList.tag == 0x30) parseAuthList(swList, out);
        if (teeList != null && teeList.tag == 0x30) parseAuthList(teeList, out);
        out.status = "ok";
    }

    private static void parseAuthList(DerElement list, Result out) {
        DerReader r = new DerReader(list.data, list.offset, list.length);
        DerElement el;
        while ((el = r.next()) != null) {
            if (!el.contextSpecific) continue;
            if (el.tagNumber == 704) {
                parseRootOfTrust(el, out);
            } else if (el.tagNumber == 705) {
                DerElement inner = new DerReader(el.data, el.offset, el.length).next();
                if (inner != null) out.osVersion = readInt(inner);
            } else if (el.tagNumber == 706) {
                DerElement inner = new DerReader(el.data, el.offset, el.length).next();
                if (inner != null) out.osPatchLevel = readInt(inner);
            }
        }
    }

    private static void parseRootOfTrust(DerElement wrapper, Result out) {
        DerElement seq = new DerReader(wrapper.data, wrapper.offset, wrapper.length).next();
        if (seq == null || seq.tag != 0x30) return;
        DerReader r = new DerReader(seq.data, seq.offset, seq.length);
        r.next(); // verifiedBootKey OCTET STRING
        DerElement locked = r.next();
        DerElement bootState = r.next();
        if (locked != null && locked.tag == 0x01 && locked.length >= 1) {
            out.deviceLocked = locked.data[locked.offset] != 0;
        }
        if (bootState != null && (bootState.tag == 0x0A || bootState.tag == 0x02)) {
            out.verifiedBootState = bootStateName(readInt(bootState));
        }
    }

    private static String securityLevelName(int level) {
        return switch (level) {
            case 0 -> "software";
            case 1 -> "tee";
            case 2 -> "strongbox";
            default -> "unknown(" + level + ")";
        };
    }

    private static String bootStateName(int state) {
        return switch (state) {
            case 0 -> "verified";
            case 1 -> "selfSigned";
            case 2 -> "unverified";
            case 3 -> "failed";
            default -> "unknown(" + state + ")";
        };
    }

    private static int readInt(DerElement el) {
        int val = 0;
        for (int i = 0; i < el.length; i++) {
            val = (val << 8) | (el.data[el.offset + i] & 0xFF);
        }
        return val;
    }

    private static String truncate(String s) {
        return s.length() > 80 ? s.substring(0, 80) : s;
    }

    private static final class DerElement {
        final int tag;
        final boolean contextSpecific;
        final int tagNumber;
        final byte[] data;
        final int offset;
        final int length;

        DerElement(int tag, boolean contextSpecific, int tagNumber, byte[] data, int offset, int length) {
            this.tag = tag;
            this.contextSpecific = contextSpecific;
            this.tagNumber = tagNumber;
            this.data = data;
            this.offset = offset;
            this.length = length;
        }
    }

    private static final class DerReader {
        private final byte[] data;
        private int pos;
        private final int end;

        DerReader(byte[] data, int offset, int length) {
            this.data = data;
            this.pos = offset;
            this.end = Math.min(data.length, offset + length);
        }

        DerElement next() {
            if (pos >= end) return null;
            int first = data[pos++] & 0xFF;
            boolean context = (first & 0xC0) == 0x80;
            int tagNumber = first & 0x1F;
            if (tagNumber == 0x1F) {
                tagNumber = 0;
                while (pos < end) {
                    int b = data[pos++] & 0xFF;
                    tagNumber = (tagNumber << 7) | (b & 0x7F);
                    if ((b & 0x80) == 0) break;
                }
            }
            if (pos >= end) return null;
            int lenByte = data[pos++] & 0xFF;
            int len;
            if ((lenByte & 0x80) == 0) {
                len = lenByte;
            } else {
                int count = lenByte & 0x7F;
                if (count == 0 || count > 4 || pos + count > end) return null;
                len = 0;
                for (int i = 0; i < count; i++) {
                    len = (len << 8) | (data[pos++] & 0xFF);
                }
            }
            if (len < 0 || pos + len > end) return null;
            int valueOffset = pos;
            pos += len;
            return new DerElement(first, context, tagNumber, data, valueOffset, len);
        }
    }
}
