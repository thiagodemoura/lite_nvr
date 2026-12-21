# People and animal detection service (YOLOX-Tiny, Apache 2.0, from Megvii's release).
FROM python:3.12-slim
WORKDIR /app
COPY requirements.txt model.sha256 ./
RUN pip install --no-cache-dir -r requirements.txt
ADD https://github.com/Megvii-BaseDetection/YOLOX/releases/download/0.1.1rc0/yolox_tiny.onnx yolox_tiny.onnx
# the build fails if the file is not the one that was checked
RUN sha256sum -c model.sha256 && chmod 0444 yolox_tiny.onnx
COPY app.py ./
USER 1000
EXPOSE 8000
CMD ["python", "app.py"]
