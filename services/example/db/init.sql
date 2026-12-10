-- Rol y schema propios del servicio: el rol solo accede a su schema.
CREATE ROLE example LOGIN PASSWORD 'example';
CREATE SCHEMA example AUTHORIZATION example;
ALTER ROLE example SET search_path = example;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
