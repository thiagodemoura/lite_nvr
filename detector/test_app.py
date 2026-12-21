import json
import threading
import unittest
import urllib.error
import urllib.request

import numpy as np

import app


def raw_output(*objects):
    """An untouched YOLOX output (1, 3549, 85) with objects given as (anchor, class, score)."""
    out = np.zeros((1, 3549, 85), dtype=np.float32)
    for anchor, cls, score in objects:
        out[0, anchor, 0:4] = [0.5, 0.5, np.log(4), np.log(4)]
        out[0, anchor, 4] = 1.0
        out[0, anchor, 5 + cls] = score
    return out


class FakeSession:
    def __init__(self, out):
        self.out = out
        self.shape = None

    def get_inputs(self):
        return [type("I", (), {"name": "images"})()]

    def run(self, _, feed):
        self.shape = feed["images"].shape
        return [self.out]


class ModelTest(unittest.TestCase):
    def test_preprocess_letterboxes_to_416(self):
        blob, ratio = app.preprocess(np.full((208, 832, 3), 200, dtype=np.uint8))
        self.assertEqual(blob.shape, (1, 3, 416, 416))
        self.assertAlmostEqual(ratio, 0.5)
        self.assertEqual(blob[0, 0, 0, 0], 200)
        self.assertEqual(blob[0, 0, 415, 0], 114)  # padding

    def test_detect_names_and_scales_boxes(self):
        session = FakeSession(raw_output((0, 0, 0.9), (2000, 16, 0.6), (3000, 2, 0.1)))
        got = app.detect(session, np.zeros((832, 832, 3), dtype=np.uint8))
        self.assertEqual(session.shape, (1, 3, 416, 416))
        self.assertEqual([p["label"] for p in got], ["person", "dog"])
        self.assertAlmostEqual(got[0]["confidence"], 0.9, places=5)
        # first cell of stride 8: center (4, 4), size 32, on an image twice the model size
        self.assertEqual((got[0]["x_min"], got[0]["y_min"], got[0]["x_max"], got[0]["y_max"]), (0, 0, 40, 40))

    def test_overlapping_boxes_of_one_class_are_merged(self):
        got = app.detect(FakeSession(raw_output((0, 0, 0.9), (1, 0, 0.8))), np.zeros((416, 416, 3), dtype=np.uint8))
        self.assertEqual(len(got), 1)


class HTTPTest(unittest.TestCase):
    def setUp(self):
        def decode(data):
            if data != b"jpeg":
                raise ValueError("not an image")
            return np.zeros((416, 416, 3), dtype=np.uint8)

        self.server = app.make_server(FakeSession(raw_output((0, 0, 0.9))), ("127.0.0.1", 0), decode)
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        self.url = "http://127.0.0.1:%d" % self.server.server_address[1]

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()

    def post(self, data, path="/v1/vision/detection", field="image"):
        body = (b"--b\r\nContent-Disposition: form-data; name=\"" + field.encode() +
                b"\"; filename=\"f.jpg\"\r\n\r\n" + data + b"\r\n--b--\r\n")
        req = urllib.request.Request(self.url + path, body, {"Content-Type": "multipart/form-data; boundary=b"})
        try:
            with urllib.request.urlopen(req) as res:
                return res.status, json.load(res)
        except urllib.error.HTTPError as e:
            return e.code, None

    def test_detection_and_health(self):
        status, body = self.post(b"jpeg")
        self.assertEqual((status, body["success"], body["predictions"][0]["label"]), (200, True, "person"))
        self.assertEqual(urllib.request.urlopen(self.url + "/healthz").status, 200)

    def test_bad_requests(self):
        self.assertEqual(self.post(b"nope")[0], 400)
        self.assertEqual(self.post(b"jpeg", field="other")[0], 400)
        self.assertEqual(self.post(b"jpeg", path="/x")[0], 404)


if __name__ == "__main__":
    unittest.main()
