package fixture

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/wfercosta/sandbox-repasse-platform/app/internal/postgres"
)

// DispatchOutbox uses a lease to survive a crash between sending and marking a message.
func DispatchOutbox(ctx context.Context, db *sql.DB, send func(context.Context, postgres.Event) error) (bool, error) {
	var payload []byte
	var id, token string
	err := db.QueryRowContext(ctx, `UPDATE public.outbox SET processamento_ate=now()+interval '15 seconds',
 token_processamento=gen_random_uuid(),tentativas=tentativas+1
 WHERE id=(SELECT id FROM public.outbox WHERE publicada_em IS NULL
 AND schema_origem='payout' AND tipo_mensagem=$1
 AND (proxima_tentativa_em IS NULL OR proxima_tentativa_em<=now())
 AND (processamento_ate IS NULL OR processamento_ate<now())
 ORDER BY criada_em,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING id,payload,token_processamento`, postgres.PixScheduleCommand).Scan(&id, &payload, &token)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var e postgres.Event
	if err = json.Unmarshal(payload, &e); err != nil {
		return false, err
	}
	if err = send(ctx, e); err != nil {
		return false, err
	}
	result, err := db.ExecContext(ctx, `UPDATE public.outbox SET publicada_em=now(),processamento_ate=NULL,token_processamento=NULL
 WHERE id=$1 AND token_processamento=$2`, id, token)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}
