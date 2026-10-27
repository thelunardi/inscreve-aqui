-- Módulo events: local e descrição do evento.
--
-- location é NOT NULL sem valor padrão, o que só funciona com a tabela vazia.
-- Vale enquanto o sistema não está em produção; depois disso, uma coluna
-- obrigatória nova precisaria de um valor padrão ou de um preenchimento prévio.

-- +goose Up
ALTER TABLE events
    ADD COLUMN location    text NOT NULL,
    -- Opcional; texto vazio significa sem descrição, o que evita NULL no código.
    ADD COLUMN description text NOT NULL DEFAULT '',
    ADD CONSTRAINT ck_events_location CHECK (btrim(location) <> '');

-- +goose Down
ALTER TABLE events
    DROP CONSTRAINT ck_events_location,
    DROP COLUMN description,
    DROP COLUMN location;
