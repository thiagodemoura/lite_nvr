"""People and animal detection for LiteNVR: YOLOX-Tiny (COCO) behind a small HTTP API.

POST /v1/vision/detection (multipart field "image") ->
{"success": true, "predictions": [{"label", "confidence", "x_min", "y_min", "x_max", "y_max"}]}
"""
import io
import json
import os
import threading
import time
from email import policy
from email.parser import BytesParser
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import numpy as np

SIZE = 416
MIN_SCORE = 0.25  # LiteNVR applies the confidence the user chose
MAX_BODY = 5 << 20
CLASSES = (
    "person,bicycle,car,motorcycle,airplane,bus,train,truck,boat,traffic light,fire hydrant,stop sign,"
    "parking meter,bench,bird,cat,dog,horse,sheep,cow,elephant,bear,zebra,giraffe,backpack,umbrella,handbag,"
    "tie,suitcase,frisbee,skis,snowboard,sports ball,kite,baseball bat,baseball glove,skateboard,surfboard,"
    "tennis racket,bottle,wine glass,cup,fork,knife,spoon,bowl,banana,apple,sandwich,orange,broccoli,carrot,"
    "hot dog,pizza,donut,cake,chair,couch,potted plant,bed,dining table,toilet,tv,laptop,mouse,remote,"
    "keyboard,cell phone,microwave,oven,toaster,sink,refrigerator,book,clock,vase,scissors,teddy bear,"
    "hair drier,toothbrush"
).split(",")


def resize(img, height, width):
    """Bilinear resize of an (h, w, 3) array."""
    h, w = img.shape[:2]
    y = np.clip((np.arange(height) + 0.5) * h / height - 0.5, 0, h - 1)
    x = np.clip((np.arange(width) + 0.5) * w / width - 0.5, 0, w - 1)
    y0, x0 = y.astype(int), x.astype(int)
    y1, x1 = np.minimum(y0 + 1, h - 1), np.minimum(x0 + 1, w - 1)
    wy, wx = (y - y0)[:, None, None], (x - x0)[None, :, None]
    img = img.astype(np.float32)
    top = img[y0][:, x0] * (1 - wx) + img[y0][:, x1] * wx
    bottom = img[y1][:, x0] * (1 - wx) + img[y1][:, x1] * wx
    return top * (1 - wy) + bottom * wy


def preprocess(rgb):
    """The model takes BGR, 0-255, the image at the top left of a gray 416x416 square."""
    ratio = min(SIZE / rgb.shape[0], SIZE / rgb.shape[1])
    h, w = max(1, round(rgb.shape[0] * ratio)), max(1, round(rgb.shape[1] * ratio))
    canvas = np.full((SIZE, SIZE, 3), 114, dtype=np.float32)
    canvas[:h, :w] = resize(rgb, h, w)[:, :, ::-1]
    return canvas.transpose(2, 0, 1)[None], ratio


def grid():
    cells, strides = [], []
    for stride in (8, 16, 32):
        n = SIZE // stride
        ys, xs = np.meshgrid(np.arange(n), np.arange(n), indexing="ij")
        cells.append(np.stack((xs, ys), axis=2).reshape(-1, 2))
        strides.append(np.full((n * n, 1), stride))
    return np.concatenate(cells), np.concatenate(strides)


GRID, STRIDES = grid()


def nms(boxes, scores, limit=0.45):
    order, keep = scores.argsort()[::-1], []
    area = (boxes[:, 2] - boxes[:, 0]) * (boxes[:, 3] - boxes[:, 1])
    while order.size:
        i, rest = order[0], order[1:]
        keep.append(i)
        low = np.maximum(boxes[i, :2], boxes[rest, :2])
        high = np.minimum(boxes[i, 2:], boxes[rest, 2:])
        inter = np.prod(np.clip(high - low, 0, None), axis=1)
        order = rest[inter / (area[i] + area[rest] - inter + 1e-9) <= limit]
    return keep


def detect(session, rgb):
    blob, ratio = preprocess(rgb)
    out = session.run(None, {session.get_inputs()[0].name: blob})[0][0]
    center = (out[:, :2] + GRID) * STRIDES
    size = np.exp(out[:, 2:4]) * STRIDES
    scores = out[:, 4:5] * out[:, 5:]
    classes = scores.argmax(axis=1)
    best = scores[np.arange(len(scores)), classes]
    mask = best >= MIN_SCORE
    center, size, classes, best = center[mask], size[mask], classes[mask], best[mask]
    boxes = np.concatenate((center - size / 2, center + size / 2), axis=1) / ratio
    boxes = np.clip(boxes, 0, [rgb.shape[1], rgb.shape[0]] * 2)
    found = []
    for cls in np.unique(classes):
        index = np.flatnonzero(classes == cls)
        for i in index[nms(boxes[index], best[index])]:
            x0, y0, x1, y1 = (int(round(float(v))) for v in boxes[i])
            found.append({"label": CLASSES[cls], "confidence": float(best[i]),
                          "x_min": x0, "y_min": y0, "x_max": x1, "y_max": y1})
    return sorted(found, key=lambda p: -p["confidence"])


def decode_jpeg(data):
    from PIL import Image

    return np.asarray(Image.open(io.BytesIO(data)).convert("RGB"))


def image_field(content_type, body):
    message = BytesParser(policy=policy.HTTP).parsebytes(b"Content-Type: " + content_type.encode() + b"\r\n\r\n" + body)
    for part in message.iter_parts():
        if part.get_param("name", header="content-disposition") == "image":
            return part.get_payload(decode=True)
    return None


def make_server(session, address, decode=decode_jpeg):
    lock = threading.Lock()  # one inference at a time: the CPU limit is small

    class Handler(BaseHTTPRequestHandler):
        timeout = 30

        def reply(self, status, body):
            data = json.dumps(body).encode()
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def do_GET(self):
            ok = self.path == "/healthz"
            self.reply(200 if ok else 404, {"success": ok})

        def do_POST(self):
            if self.path != "/v1/vision/detection":
                return self.reply(404, {"success": False})
            try:
                length = int(self.headers.get("Content-Length", 0))
                if not 0 < length <= MAX_BODY:
                    raise ValueError("bad length")
                data = image_field(self.headers.get("Content-Type", ""), self.rfile.read(length))
                if not data:
                    raise ValueError("no image")
                rgb = decode(data)
            except Exception as e:  # anything wrong with what was sent
                return self.reply(400, {"success": False, "error": str(e)})
            with lock:
                start = time.monotonic()
                predictions = detect(session, rgb)
                print("detect: %.0f ms, %d object(s)" % ((time.monotonic() - start) * 1000, len(predictions)), flush=True)
            self.reply(200, {"success": True, "predictions": predictions})

        def log_message(self, *args):
            pass

    return ThreadingHTTPServer(address, Handler)


def main():
    import onnxruntime

    options = onnxruntime.SessionOptions()
    options.intra_op_num_threads = int(os.environ.get("THREADS", "1"))
    session = onnxruntime.InferenceSession(os.environ.get("MODEL", "/app/yolox_tiny.onnx"), options,
                                           providers=["CPUExecutionProvider"])
    make_server(session, ("0.0.0.0", int(os.environ.get("PORT", "8000")))).serve_forever()


if __name__ == "__main__":
    main()
