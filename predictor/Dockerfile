# 物性の予測（学習と予測の計算だけの HTTP サービス）のイメージ。DB の接続も秘密も受け取らない。
# ビルドの文脈は predictor/（docker-compose.yml が指す）。部品の版は requirements.txt で固定する。
FROM python:3.14.11-slim
# 計算が小さいので、スレッドは 1 本にする（mixsim_predictor/model.py の _fit と同じ理由）
ENV PYTHONUNBUFFERED=1 OPENBLAS_NUM_THREADS=1 OMP_NUM_THREADS=1
WORKDIR /app
COPY requirements.txt ./
RUN pip install --no-cache-dir -r requirements.txt
COPY mixsim_predictor ./mixsim_predictor
# root 以外で実行する
USER 10001:10001
EXPOSE 8000
ENTRYPOINT ["python", "-m", "mixsim_predictor"]
CMD ["serve"]
