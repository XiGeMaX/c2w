import base64
import json
import unittest
import zlib

from parse_sloop_share import ShareError, decode_share, extract_token


def make_token(wire):
    raw = json.dumps(wire, ensure_ascii=False, separators=(",", ":")).encode()
    compressor = zlib.compressobj(level=9, wbits=-zlib.MAX_WBITS)
    compressed = compressor.compress(raw) + compressor.flush()
    encoded = base64.urlsafe_b64encode(compressed).decode().rstrip("=")
    return "z." + encoded


def compact_share():
    return [
        1,
        {
            "t": "四班轮转",
            "z": "Asia/Shanghai",
            "r": 1,
            "d": 12,
            "b": 0,
            "bm": 3,
            "i": 1,
            "c": [
                ["w", "白班", "08:00", "20:00", "sun", "day", 0, "门禁卡"],
                ["w", "夜班", "20:00", "08:00", "clay", "night", 1],
                ["o", "休息", "00:00", "00:00", "sage", "off", 0],
                ["w", "24 小时", "08:00", "08:00", "fuchsia", "long", 1],
            ],
        },
        [
            ["day", "w", "白班", "08:00", "20:00", 0, "sun", 1],
            ["night", "w", "夜班", "20:00", "08:00", 1, "clay", 1],
            ["off", "o", "休息", "00:00", "00:00", 0, "sage", 1],
            ["long", "w", "24 小时", "08:00", "08:00", 1, "fuchsia", 1],
        ],
    ]


class ParseSloopShareTests(unittest.TestCase):
    def test_extracts_url_hash_and_query(self):
        token = make_token(compact_share())
        self.assertEqual(extract_token(f"https://example.com/#share={token}"), token)
        self.assertEqual(extract_token(f"https://example.com/?share={token}"), token)

    def test_expands_compact_plan_and_presets(self):
        share = decode_share(make_token(compact_share()))
        plan = share["plan"]
        self.assertEqual(plan["title"], "四班轮转")
        self.assertEqual(plan["timezone"], "Asia/Shanghai")
        self.assertTrue(plan["includeRest"])
        self.assertFalse(plan["backwardCycle"])
        self.assertEqual(plan["todayIndex"], 1)
        self.assertEqual(plan["cycle"][0]["kind"], "work")
        self.assertEqual(plan["cycle"][2]["kind"], "off")
        self.assertEqual(plan["cycle"][0]["note"], "门禁卡")
        self.assertEqual(plan["cycle"][1]["note"], "")
        self.assertEqual(share["presets"][0]["visibleOnHome"], True)

    def test_rejects_out_of_range_today_index(self):
        wire = compact_share()
        wire[1]["i"] = 4
        with self.assertRaisesRegex(ShareError, "todayIndex"):
            decode_share(make_token(wire))

    def test_rejects_missing_preset_reference(self):
        wire = compact_share()
        wire[1]["c"][0][5] = "missing"
        with self.assertRaisesRegex(ShareError, "does not reference"):
            decode_share(make_token(wire))

    def test_rejects_truncated_deflate_stream(self):
        token = make_token(compact_share())
        with self.assertRaisesRegex(ShareError, "truncated"):
            decode_share(token[:-8])


if __name__ == "__main__":
    unittest.main()
