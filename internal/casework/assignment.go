package casework

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"openxcms/internal/processor"
)

// assignJudge records either the designation on a pending opening filing or
// a presiding assignment on an open case. Issued documents retain their judge.
func (w *worker) assignJudge(ctx context.Context, env *processor.Env) (any, string, error) {
	var in struct {
		JudgeID uuid.UUID `json:"judgeId"`
	}
	if err := decode(env.Command.Body.Input, &in); err != nil || in.JudgeID == uuid.Nil {
		return reject("Enter a judicial officer's account ID.")
	}
	roles, err := workspaceRoles(ctx, env.Tx, env.Command.Authority)
	if err != nil {
		return nil, "", err
	}
	if !contains(roles, "clerk") {
		return reject("Only a clerk may assign the presiding judge.")
	}
	judges, err := workspaceRoles(ctx, env.Tx, in.JudgeID.String())
	if err != nil {
		return nil, "", err
	}
	var active bool
	err = env.Tx.QueryRow(ctx, `SELECT status='active' AND kind='staff' FROM app_user WHERE user_id=$1 FOR SHARE`, in.JudgeID).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject("Choose an active judicial officer.")
	}
	if err != nil {
		return nil, "", err
	}
	if !active || !contains(judges, "judge") {
		return reject("Choose an active judicial officer.")
	}
	if env.Command.Body.Type == "filing.assignJudge" {
		fw, why, err := w.filingWork(ctx, env, "assign a judge to")
		if fw == nil {
			return nil, why, err
		}
		if fw.opening == nil || fw.issued {
			return reject("Assign the judge on an opening filing before issuing its documents.")
		}
		if _, err := env.Tx.Exec(ctx, `UPDATE filing SET opening_judge=$2,revision=revision+1 WHERE filing_id=$1`, fw.ID, in.JudgeID); err != nil {
			return nil, "", err
		}
		if err := env.Audit(ctx, "filing.assignJudge", "filing", fw.ID.String()); err != nil {
			return nil, "", err
		}
		return map[string]any{"filingId": fw.ID, "judgeId": in.JudgeID}, "", env.RecordChanged(ctx, "filing", fw.ID.String())
	}
	sc, why, err := w.staffOnCase(ctx, env, "assign a judge")
	if sc == nil {
		return nil, why, err
	}
	if _, err := env.Tx.Exec(ctx, `UPDATE judicial_assignment SET until_at=$2 WHERE case_id=$1 AND until_at IS NULL`, sc.id, env.Now); err != nil {
		return nil, "", err
	}
	if err := recordAssignment(ctx, env, sc.id, in.JudgeID); err != nil {
		return nil, "", err
	}
	if _, err := courtEvent(ctx, env, sc, "case.assignJudge", in); err != nil {
		return nil, "", err
	}
	return map[string]any{"caseId": sc.id, "judgeId": in.JudgeID, "revision": sc.revision + 1}, "", env.RecordChanged(ctx, "court_case", sc.id.String())
}

func recordAssignment(ctx context.Context, env *processor.Env, caseID, judge uuid.UUID) error {
	_, err := env.Tx.Exec(ctx, `INSERT INTO judicial_assignment(case_id,judge_id,assignment_role,from_at,command_id) VALUES($1,$2,'presiding',$3,$4)`, caseID, judge, env.Now, env.Command.ID)
	return err
}
