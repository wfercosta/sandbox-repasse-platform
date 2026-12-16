-- +goose Up
-- Isolate the local test doubles and preserve decisions in existing demo volumes.
CREATE SCHEMA fixture;
ALTER TABLE payout.psp_simulado SET SCHEMA fixture;
CREATE ROLE repasse_fixture LOGIN PASSWORD 'local';
REVOKE ALL ON fixture.psp_simulado FROM repasse;
REVOKE UPDATE ON public.outbox FROM repasse;
GRANT USAGE ON SCHEMA fixture, ledger, payout TO repasse_fixture;
GRANT SELECT, INSERT ON fixture.psp_simulado TO repasse_fixture;
GRANT SELECT ON ALL TABLES IN SCHEMA ledger, payout TO repasse_fixture;
GRANT SELECT, UPDATE ON public.outbox TO repasse_fixture;
