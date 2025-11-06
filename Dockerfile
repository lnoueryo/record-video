FROM golang:1.25-alpine

WORKDIR /app

# air (ホットリロードツール) のインストール
RUN go install github.com/air-verse/air@latest

# 開発用ポート
EXPOSE 8080

CMD ["air", "-c", ".air.toml"]