# build the binary
FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 go build -o /assignment4 .

# small image with the binary and the files it reads
FROM alpine:latest
WORKDIR /app
COPY --from=build /assignment4 ./
COPY schema.sql ./
COPY templates ./templates
COPY data ./data
ENTRYPOINT ["./assignment4"]
