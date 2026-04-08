# Stage 1: Build the Go plugin
FROM heroiclabs/nakama-pluginbuilder:latest AS builder

WORKDIR /backend
COPY . .
RUN go build --trimpath -buildmode=plugin -o ./build/nakama-plugin.so .

# Stage 2: Run Nakama with the compiled plugin
FROM heroiclabs/nakama:latest

COPY --from=builder /backend/build/nakama-plugin.so /nakama/data/modules/nakama-plugin.so

EXPOSE 7349 7350 7351

ENTRYPOINT ["/bin/sh", "-ecx", \
  "/nakama/nakama migrate up --database.address ${DB_ADDRESS} && \
   exec /nakama/nakama \
     --name nakama1 \
     --database.address ${DB_ADDRESS} \
     --logger.level DEBUG \
     --session.token_expiry_sec 7200 \
     --runtime.path /nakama/data/modules"]