package storage

// Pending items are not failures. On connection loss a command may already
// be in flight; never present those items as safe to resubmit automatically.
func (s Store) InterruptModelPrintJob(id int64) error {
	return s.closePendingBatch(id, "interrupted", "连接或执行中断，请核对设备状态后再试")
}

func (s Store) CancelPendingModelPrintItems(id int64) error {
	return s.closePendingBatch(id, "cancelled", "已取消，未下发")
}

func (s Store) closePendingBatch(id int64, status, message string) error {
	db, err := s.openReadWrite()
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := utcNow()
	res, err := tx.Exec(`UPDATE model_print_job_items SET status=?, error=?, completed_at=? WHERE job_id=? AND status='pending'`, status, message, now, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	if _, err = tx.Exec(`UPDATE model_print_jobs SET status=?, completed_at=? WHERE id=?`, status, now, id); err != nil {
		return err
	}
	return tx.Commit()
}
