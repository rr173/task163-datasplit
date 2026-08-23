FROM docker.m.daocloud.io/library/golang:1.26.3-bookworm AS build

WORKDIR /app
ENV GOPROXY=https://goproxy.cn,direct GOSUMDB=sum.golang.google.cn GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /datasplit ./cmd/datasplit

FROM docker.m.daocloud.io/library/alpine:3.20
COPY --from=build /datasplit /datasplit
ENTRYPOINT ["/datasplit"]
CMD ["--smoke-test"]
