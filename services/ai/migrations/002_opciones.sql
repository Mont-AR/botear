-- Opciones avanzadas de cada conexión. Vacío o 0: lo que decida Botear o el modelo.
ALTER TABLE ai_connections
    -- Máximo de tokens por respuesta, pensamiento incluido. 0: Botear elige según el uso.
    ADD COLUMN max_tokens integer NOT NULL DEFAULT 0,
    -- adaptive, enabled u off (solo Claude). Vacío: lo que haga el modelo.
    ADD COLUMN thinking   text NOT NULL DEFAULT '',
    -- low, medium, high, xhigh o max (Claude); low, medium o high (OpenAI). Vacío: el del modelo.
    ADD COLUMN effort     text NOT NULL DEFAULT '';
