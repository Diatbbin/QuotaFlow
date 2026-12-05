package sqlc_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	db "github.com/diatbbin/QuotaFlow/db/sqlc"
	"github.com/stretchr/testify/require"
	"github.com/diatbbin/QuotaFlow/util"
)

func TestTransferTokensTx(t *testing.T) {
	store := db.NewStore(testDB)

	tool := util.RandomTool()
	aiTool1 := createAiToolForRandomUser(t, tool)
	aiTool2 := createAiToolForRandomUser(t, tool)

	fmt.Printf(">> Initial spare tokens: t1: %v, t2: %v\n", db.SpareTokens(aiTool1), db.SpareTokens(aiTool2))

	n := 10
	tokens := int64(10)

	errs := make(chan error)
	results := make(chan db.TransferTokensTxResult)

	for i := 0; i < n; i++ {
		go func() {
			result, err := store.TransferTokensTx(context.Background(), db.TransferTokensTxParams{
				FromAiToolID: aiTool1.ID,
				ToAiToolID:   aiTool2.ID,
				Tokens:       tokens,
			})

			errs <- err
			results <- result
		}()
	}

	existed := make(map[int]bool)

	for i := 0; i < n; i++ {
		err := <-errs
		require.NoError(t, err)

		result := <-results
		require.NotEmpty(t, result)

		transfer := result.Transfer
		require.NotEmpty(t, transfer)
		require.Equal(t, aiTool1.ID, transfer.FromAiToolID)
		require.Equal(t, aiTool2.ID, transfer.ToAiToolID)
		require.Equal(t, tokens, transfer.Tokens)
		require.NotZero(t, transfer.ID)
		require.NotZero(t, transfer.CreatedAt)

		_, err = store.GetTokenTransfer(context.Background(), transfer.ID)
		require.NoError(t, err)

		from := result.FromAiTool
		require.NotEmpty(t, from)
		require.Equal(t, aiTool1.ID, from.ID)

		to := result.ToAiTool
		require.NotEmpty(t, to)
		require.Equal(t, aiTool2.ID, to.ID)

		fmt.Printf(">> after tx spare tokens: t1: %v, t2: %v\n", db.SpareTokens(from), db.SpareTokens(to))
		diff1 := db.SpareTokens(aiTool1) - db.SpareTokens(from)
		diff2 := db.SpareTokens(to) - db.SpareTokens(aiTool2)
		require.Equal(t, diff1, diff2)
		require.True(t, diff1 > 0)
		require.True(t, diff1%tokens == 0)

		k := int(diff1 / tokens)
		require.True(t, k >= 1 && k <= n)
		require.NotContains(t, existed, k)
		existed[k] = true
	}

	updated1, err := store.GetAiTool(context.Background(), aiTool1.ID)
	require.NoError(t, err)

	updated2, err := store.GetAiTool(context.Background(), aiTool2.ID)
	require.NoError(t, err)

	fmt.Printf(">> Final spare tokens: t1: %v, t2: %v\n", db.SpareTokens(updated1), db.SpareTokens(updated2))
	require.Equal(t, db.SpareTokens(aiTool1)-int64(n)*tokens, db.SpareTokens(updated1))
	require.Equal(t, db.SpareTokens(aiTool2)+int64(n)*tokens, db.SpareTokens(updated2))
	require.Equal(t, aiTool1.TokenLimit, updated1.TokenLimit)
	require.Equal(t, aiTool2.TokenLimit, updated2.TokenLimit)
	require.Equal(t, aiTool1.TransferBalance-int64(n)*tokens, updated1.TransferBalance)
	require.Equal(t, aiTool2.TransferBalance+int64(n)*tokens, updated2.TransferBalance)
}

func TestTransferTokensTxDeadlock(t *testing.T) {
	store := db.NewStore(testDB)

	tool := util.RandomTool()	
	aiTool1 := createAiToolForRandomUser(t, tool)
	aiTool2 := createAiToolForRandomUser(t, tool)

	fmt.Printf(">> Initial spare tokens: t1: %v, t2: %v\n", db.SpareTokens(aiTool1), db.SpareTokens(aiTool2))

	n := 20
	tokens := int64(10)

	errs := make(chan error)

	for i := 0; i < n; i++ {
		fromID := aiTool1.ID
		toID := aiTool2.ID

		if i%2 == 1 {
			fromID = aiTool2.ID
			toID = aiTool1.ID
		}

		go func() {
			_, err := store.TransferTokensTx(context.Background(), db.TransferTokensTxParams{
				FromAiToolID: fromID,
				ToAiToolID:   toID,
				Tokens:       tokens,
			})
			errs <- err
		}()
	}

	for i := 0; i < n; i++ {
		err := <-errs
		require.NoError(t, err)
	}

	updated1, err := store.GetAiTool(context.Background(), aiTool1.ID)
	require.NoError(t, err)

	updated2, err := store.GetAiTool(context.Background(), aiTool2.ID)
	require.NoError(t, err)

	fmt.Printf(">> Final spare tokens: t1: %v, t2: %v\n", db.SpareTokens(updated1), db.SpareTokens(updated2))
	require.Equal(t, db.SpareTokens(aiTool1), db.SpareTokens(updated1))
	require.Equal(t, db.SpareTokens(aiTool2), db.SpareTokens(updated2))
}

func TestTransferTokensTxInsufficientSpare(t *testing.T) {
	store := db.NewStore(testDB)

	tool := util.RandomTool()
	sender := createAiToolForRandomUser(t, tool)
	recipient := createAiToolForRandomUser(t, tool)

	_, err := testDB.ExecContext(context.Background(),
		`UPDATE ai_tools SET tokens_used = token_limit WHERE id = $1`, sender.ID)
	require.NoError(t, err)

	_, err = store.TransferTokensTx(context.Background(), db.TransferTokensTxParams{
		FromAiToolID: sender.ID,
		ToAiToolID:   recipient.ID,
		Tokens:       1,
	})
	require.ErrorIs(t, err, db.ErrInsufficientTokens)
}

func TestTransferTokensTxSameUser(t *testing.T) {
	store := db.NewStore(testDB)

	username := createRandomUser(t).Username
	from := createAiToolForSpecificUserAndTool(t, username, "cursor")
	to := createAiToolForSpecificUserAndTool(t, username, "copilot")

	_, err := store.TransferTokensTx(context.Background(), db.TransferTokensTxParams{
		FromAiToolID: from.ID,
		ToAiToolID:   to.ID,
		Tokens:       1,
	})
	require.ErrorIs(t, err, db.ErrTransferSameUser)
}

func TestTransferTokensTxDifferentAiTool(t *testing.T) {
	store := db.NewStore(testDB)

	from := createAiToolForSpecificUserAndTool(t, createRandomUser(t).Username, "cursor")
	to := createAiToolForSpecificUserAndTool(t, createRandomUser(t).Username, "copilot")

	_, err := store.TransferTokensTx(context.Background(), db.TransferTokensTxParams{
		FromAiToolID: from.ID,
		ToAiToolID:   to.ID,
		Tokens:       1,
	})
	require.ErrorIs(t, err, db.ErrTransferDifferentAiTool)
}

func TestSubscriptionLimitKeepsTransferBalance(t *testing.T) {
	store := db.NewStore(testDB)

	tool := util.RandomTool()
	from := createAiToolForRandomUser(t, tool)
	to := createAiToolForRandomUser(t, tool)

	result, err := store.TransferTokensTx(context.Background(), db.TransferTokensTxParams{
		FromAiToolID: from.ID,
		ToAiToolID:   to.ID,
		Tokens:       50,
	})
	require.NoError(t, err)
	require.Equal(t, from.TokenLimit, result.FromAiTool.TokenLimit)
	require.Equal(t, to.TokenLimit, result.ToAiTool.TokenLimit)
	require.Equal(t, int64(-50), result.FromAiTool.TransferBalance)
	require.Equal(t, int64(50), result.ToAiTool.TransferBalance)

	updated, err := store.UpdateAiToolTokenLimit(context.Background(), db.UpdateAiToolTokenLimitParams{
		TokenLimit: to.TokenLimit + 100,
		ID:         to.ID,
		Username:   to.Username,
	})
	require.NoError(t, err)
	require.Equal(t, to.TokenLimit+100, updated.TokenLimit)
	require.Equal(t, int64(50), updated.TransferBalance)
	require.Equal(t, db.SpareTokens(result.ToAiTool)+100, db.SpareTokens(updated))
}

func TestTransferWritesEmailOutbox(t *testing.T) {
	store := db.NewStore(testDB)

	tool := util.RandomTool()
	from := createAiToolForRandomUser(t, tool)
	to := createAiToolForRandomUser(t, tool)
	sender, err := store.GetUser(context.Background(), from.Username)
	require.NoError(t, err)

	result, err := store.TransferTokensTx(context.Background(), db.TransferTokensTxParams{
		FromAiToolID:      from.ID,
		ToAiToolID:        to.ID,
		Tokens:            50,
		RecipientUsername: to.Username,
		SenderEmail:       sender.Email,
	})
	require.NoError(t, err)
	require.NotZero(t, result.EmailOutbox.ID)
	require.Equal(t, "pending", result.EmailOutbox.Status)
	require.Equal(t, to.Username, result.EmailOutbox.RecipientUsername)
	require.Equal(t, sender.Email, result.EmailOutbox.SenderEmail)
	require.Equal(t, int64(50), result.EmailOutbox.Tokens)
	require.True(t, result.EmailOutbox.TransferID.Valid)
	require.Equal(t, result.Transfer.ID, result.EmailOutbox.TransferID.Int64)

	_, err = testDB.ExecContext(context.Background(),
		`UPDATE ai_tools SET tokens_used = token_limit + transfer_balance WHERE id = $1`, from.ID)
	require.NoError(t, err)

	_, err = store.TransferTokensTx(context.Background(), db.TransferTokensTxParams{
		FromAiToolID:      from.ID,
		ToAiToolID:        to.ID,
		Tokens:            1,
		RecipientUsername: to.Username,
		SenderEmail:       sender.Email,
	})
	require.ErrorIs(t, err, db.ErrInsufficientTokens)

	var countAfter int
	err = testDB.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM transfer_email_outbox WHERE recipient_username = $1`, to.Username).Scan(&countAfter)
	require.NoError(t, err)
	require.Equal(t, 1, countAfter)
}

func TestTransferEmailOutboxClaimAndRetry(t *testing.T) {
	store := db.NewStore(testDB)
	ctx := context.Background()

	tool := util.RandomTool()
	from := createAiToolForRandomUser(t, tool)
	to := createAiToolForRandomUser(t, tool)
	sender, err := store.GetUser(ctx, from.Username)
	require.NoError(t, err)

	result, err := store.TransferTokensTx(ctx, db.TransferTokensTxParams{
		FromAiToolID:      from.ID,
		ToAiToolID:        to.ID,
		Tokens:            50,
		RecipientUsername: to.Username,
		SenderEmail:       sender.Email,
	})
	require.NoError(t, err)
	outboxID := result.EmailOutbox.ID

	claimed, err := store.ClaimTransferEmailOutbox(ctx, outboxID)
	require.NoError(t, err)
	require.Equal(t, "sending", claimed.Status)

	_, err = store.ClaimTransferEmailOutbox(ctx, outboxID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	err = store.ReleaseTransferEmailOutbox(ctx, outboxID)
	require.NoError(t, err)

	pending, err := store.ListPendingTransferEmailOutbox(ctx, db.ListPendingTransferEmailOutboxParams{
		CreatedAt: time.Now(),
		Limit:     20,
	})
	require.NoError(t, err)
	require.True(t, outboxListed(pending, outboxID))

	_, err = store.ClaimTransferEmailOutbox(ctx, outboxID)
	require.NoError(t, err)
	_, err = testDB.ExecContext(ctx, `UPDATE transfer_email_outbox SET updated_at = $1 WHERE id = $2`, time.Now().Add(-3*time.Minute), outboxID)
	require.NoError(t, err)
	err = store.ResetStaleTransferEmailOutbox(ctx, time.Now().Add(-2*time.Minute))
	require.NoError(t, err)

	released, err := store.ClaimTransferEmailOutbox(ctx, outboxID)
	require.NoError(t, err)
	require.Equal(t, "sending", released.Status)

	err = store.MarkTransferEmailOutboxFailed(ctx, outboxID)
	require.NoError(t, err)

	pending, err = store.ListPendingTransferEmailOutbox(ctx, db.ListPendingTransferEmailOutboxParams{
		CreatedAt: time.Now(),
		Limit:     20,
	})
	require.NoError(t, err)
	require.False(t, outboxListed(pending, outboxID))
}

func outboxListed(rows []db.TransferEmailOutbox, id int64) bool {
	for _, row := range rows {
		if row.ID == id {
			return true
		}
	}
	return false
}
