FROM node:20-alpine AS builder
WORKDIR /app
ARG VITE_API_BASE=/api/v1
ARG VITE_EASTER_EGGS=false
ENV VITE_API_BASE=${VITE_API_BASE}
ENV VITE_EASTER_EGGS=${VITE_EASTER_EGGS}
COPY package*.json ./
RUN npm ci
COPY . .
RUN npm run build

FROM nginx:1.27-alpine
COPY --from=builder /app/dist /usr/share/nginx/html
COPY nginx.conf /etc/nginx/conf.d/default.conf
EXPOSE 80
