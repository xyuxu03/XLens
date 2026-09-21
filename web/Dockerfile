# XLens web console image: build the Vue app (same-origin API) and serve it
# with nginx, proxying /api/v1 and /mcp to the xlens service.
# Build context: ./web (see docker-compose.web.yml).

FROM node:22-alpine AS build
WORKDIR /src
RUN corepack enable
COPY package.json pnpm-lock.yaml .npmrc ./
RUN corepack pnpm@10.17.1 install --frozen-lockfile
COPY . .
# Same-origin deployment: empty base URL makes the app call its own origin,
# where nginx proxies /api/v1 and /mcp to the xlens backend.
ARG VITE_SERVICE_BASE_URL=""
ENV VITE_SERVICE_BASE_URL=$VITE_SERVICE_BASE_URL
RUN corepack pnpm@10.17.1 build

FROM nginx:1.27-alpine
COPY --from=build /src/dist /usr/share/nginx/html
EXPOSE 80
