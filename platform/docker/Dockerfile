# One image for every Node service; one for the gateway. Build context: repo root.
ARG SYSTEM=01-url-shortener

FROM node:24-alpine AS app
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --omit=dev --no-audit --no-fund
COPY platform ./platform
COPY systems ./systems
ENV NODE_ENV=production
USER node

FROM nginx:stable-alpine AS gateway
ARG SYSTEM
COPY systems/${SYSTEM}/gateway/nginx.conf /etc/nginx/conf.d/default.conf
COPY systems/${SYSTEM}/web /usr/share/nginx/html
