# Развёртывание FamilyQuest

Выберите описание окружения и используйте указанные в нём Compose и команды.

| Окружение | Инструкция | Хранилище и выпуск |
| --- | --- | --- |
| Разработка | [Локальный запуск](../README.md#локальный-запуск) | [Локальный Compose](../docker-compose.yml), PostgreSQL и синтетические данные. |
| Домашний экземпляр | [Запуск, бэкап и восстановление](operations.md) | [Production Compose](../docker-compose.prod.yml), резервная копия и проверка после обновления. |
| SaaS с отдельным access | [Эксплуатация SaaS](saas-operations.md) и [сервис доступа](access-service.md) | [Overlay access](../docker-compose.access.yml), Core и Access с отдельными ролями. [Саморегистрация](self-registration.md) использует [overlay provisioner](../docker-compose.onboarding.yml). |
| Общий провайдер идентификации | [Identity](../deploy/identity/README.md) | Платформа Portal выпускает ZITADEL, Login и PostgreSQL отдельно от FamilyQuest и проверяет восстановление. |

[Релизы](releases.md) описывают версионирование и выкладку. Ход проверок
и история версий фиксируются в [CHANGELOG](../CHANGELOG.md).

## Настройки

`.env` игнорируется Git. `POSTGRES_PASSWORD` — пароль PostgreSQL; тот же пароль в `DATABASE_URL` должен быть URL-encoded при наличии специальных символов. В Compose hostname БД — `postgres`, при запуске Go на хосте — `localhost:5433`.

`SESSION_SECRET` должен быть случайным секретом не менее 32 байт; `SESSION_TTL` по умолчанию `12h`. `CORS_ORIGIN` — разрешённый origin браузера. Для production задайте `PUBLIC_HOST` и существующую сеть `TRAEFIK_NETWORK`.

```bash
docker compose -f docker-compose.prod.yml config --quiet
docker compose -f docker-compose.prod.yml up --build -d
```

Production не публикует API и БД. Внешний reverse proxy завершает TLS, Traefik направляет запросы в web. API и web работают не от root, с read-only filesystem и сброшенными capabilities; PostgreSQL использует постоянный volume.
