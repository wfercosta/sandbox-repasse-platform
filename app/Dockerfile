FROM docker.io/library/golang:1.27.4-bookworm AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .

FROM builder AS build-fixture
RUN CGO_ENABLED=0 go build -trimpath -o /repasse-fixture ./cmd/repasse-fixture

FROM scratch AS fixture
COPY --from=build-fixture /repasse-fixture /repasse-fixture
USER 65532:65532
ENTRYPOINT ["/repasse-fixture"]

FROM builder AS build-service
RUN CGO_ENABLED=0 go build -trimpath -o /repasse ./cmd/repasse

FROM scratch AS service
COPY --from=build-service /repasse /repasse
USER 65532:65532
ENTRYPOINT ["/repasse"]
