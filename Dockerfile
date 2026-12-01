# syntax=docker/dockerfile:1
FROM golang:1.26-alpine
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG COMPONENT_PATH
ARG ARGUMENTS
RUN go build -o server $COMPONENT_PATH

#FROM alpine:latest as runner
#WORKDIR /app 
#COPY --from=builder server /app/server

RUN chmod +x server

CMD [ "./server", "${ARGUMENTS}"]
