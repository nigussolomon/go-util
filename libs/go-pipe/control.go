package gopipe

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"
)

// pipeModel is a durable, versioned pipe definition (control plane).
type pipeModel struct {
	ID         string `gorm:"primaryKey"`
	Name       string `gorm:"index"`
	Version    int
	Status     string // enabled | disabled
	ProjectID  string `gorm:"index"`
	Definition []byte `gorm:"type:text"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (pipeModel) TableName() string { return "pipe_definitions" }

// runModel is a durable record of one pipe execution (control plane).
type runModel struct {
	ID         string `gorm:"primaryKey"`
	PipeID     string `gorm:"index"`
	Status     string // running | succeeded | failed | partial
	Trigger    string // "manual" in v1
	Pulled     int
	Written    int
	Rejected   int
	Failed     int
	Watermark  string
	Error      string
	StartedAt  time.Time
	FinishedAt time.Time
}

func (runModel) TableName() string { return "pipe_runs" }

type runStats struct {
	Pulled, Written, Rejected, Failed int
	Watermark                         string
}

// toRun maps the internal GORM model to the exported, data-free Run view.
func toRun(rm runModel) Run {
	return Run{
		ID:         rm.ID,
		PipeID:     rm.PipeID,
		Status:     rm.Status,
		Counts:     RunCounts{Pulled: rm.Pulled, Written: rm.Written, Rejected: rm.Rejected, Failed: rm.Failed},
		Watermark:  rm.Watermark,
		Error:      rm.Error,
		StartedAt:  rm.StartedAt,
		FinishedAt: rm.FinishedAt,
	}
}

// controlStore persists definitions and runs in the durable control plane.
type controlStore struct {
	db *gorm.DB
}

func newControlStore(db *gorm.DB) *controlStore { return &controlStore{db: db} }

func (c *controlStore) autoMigrate(ctx context.Context) error {
	return c.db.WithContext(ctx).AutoMigrate(&pipeModel{}, &runModel{}, &Project{})
}

// savePipe version-stamps a definition: a new name starts at v1; a re-upload bumps
// the version and stays disabled until explicitly enabled.
func (c *controlStore) savePipe(ctx context.Context, def PipeDefinition) (*pipeModel, error) {
	var existing []pipeModel
	// Find (not First) avoids a spurious "record not found" log on first upload.
	c.db.WithContext(ctx).Where("name = ?", def.Name).Order("version DESC").Limit(1).Find(&existing)
	version := 1
	if len(existing) > 0 {
		version = existing[0].Version + 1
	}
	data, err := json.Marshal(def)
	if err != nil {
		return nil, err
	}
	pm := pipeModel{
		ID:         newID(),
		Name:       def.Name,
		Version:    version,
		Status:     "disabled",
		Definition: data,
		CreatedAt:  time.Now().UTC(),
		UpdatedAt:  time.Now().UTC(),
	}
	if err := c.db.WithContext(ctx).Create(&pm).Error; err != nil {
		return nil, err
	}
	return &pm, nil
}

// updatePipe replaces a definition in place: the version is bumped while the pipe's
// enabled/disabled status is preserved. A missing id is a 404.
func (c *controlStore) updatePipe(ctx context.Context, id string, def PipeDefinition) (*pipeModel, error) {
	var pm pipeModel
	if err := c.db.WithContext(ctx).First(&pm, "id = ?", id).Error; err != nil {
		return nil, keyed(404, PipeNotFound, map[string]any{"pipeId": id})
	}
	data, err := json.Marshal(def)
	if err != nil {
		return nil, err
	}
	pm.Name = def.Name
	pm.Version++
	// Status is deliberately preserved: editing a definition must not stop a pipe.
	pm.Definition = data
	pm.UpdatedAt = time.Now().UTC()
	if err := c.db.WithContext(ctx).Save(&pm).Error; err != nil {
		return nil, err
	}
	return &pm, nil
}

// getPipe loads and re-validates a stored definition.
func (c *controlStore) getPipe(ctx context.Context, id string) (PipeDefinition, error) {
	var pm pipeModel
	if err := c.db.WithContext(ctx).First(&pm, "id = ?", id).Error; err != nil {
		return PipeDefinition{}, keyed(404, PipeNotFound, map[string]any{"pipeId": id})
	}
	return ParseDefinition(pm.Definition)
}

func (c *controlStore) listPipes(ctx context.Context) ([]pipeModel, error) {
	var list []pipeModel
	if err := c.db.WithContext(ctx).Order("name asc").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// getPipeModel returns the full control-plane row for a pipe, or 404 when absent.
func (c *controlStore) getPipeModel(ctx context.Context, id string) (*pipeModel, error) {
	var pm pipeModel
	if err := c.db.WithContext(ctx).First(&pm, "id = ?", id).Error; err != nil {
		return nil, keyed(404, PipeNotFound, map[string]any{"pipeId": id})
	}
	return &pm, nil
}

// listRuns returns the runs for a pipe, newest first.
func (c *controlStore) listRuns(ctx context.Context, pipeID string) ([]runModel, error) {
	var runs []runModel
	if err := c.db.WithContext(ctx).Where("pipe_id = ?", pipeID).Order("started_at desc").Find(&runs).Error; err != nil {
		return nil, err
	}
	return runs, nil
}

// existsByName reports whether a definition with this name is already registered.
func (c *controlStore) existsByName(ctx context.Context, name string) bool {
	var found []pipeModel
	c.db.WithContext(ctx).Where("name = ?", name).Limit(1).Find(&found)
	return len(found) > 0
}

// getPipeStatus returns the pipe's current status, or 404 if it does not exist.
func (c *controlStore) getPipeStatus(ctx context.Context, id string) (string, error) {
	var pm pipeModel
	if err := c.db.WithContext(ctx).Select("status").First(&pm, "id = ?", id).Error; err != nil {
		return "", keyed(404, PipeNotFound, map[string]any{"pipeId": id})
	}
	return pm.Status, nil
}

func (c *controlStore) setStatus(ctx context.Context, id, status string) error {
	return c.db.WithContext(ctx).Model(&pipeModel{}).Where("id = ?", id).Update("status", status).Error
}

func (c *controlStore) createRun(ctx context.Context, pipeID string) *runModel {
	rm := runModel{
		ID:        newID(),
		PipeID:    pipeID,
		Status:    "running",
		Trigger:   ManualTrigger{}.Kind(),
		StartedAt: time.Now().UTC(),
	}
	c.db.WithContext(ctx).Create(&rm)
	return &rm
}

func (c *controlStore) finishRun(ctx context.Context, rm *runModel, status string, stats runStats, runErr string) error {
	rm.Status = status
	rm.Pulled = stats.Pulled
	rm.Written = stats.Written
	rm.Rejected = stats.Rejected
	rm.Failed = stats.Failed
	rm.Watermark = stats.Watermark
	rm.Error = runErr
	rm.FinishedAt = time.Now().UTC()
	return c.db.WithContext(ctx).Save(rm).Error
}

func (c *controlStore) getRun(ctx context.Context, runID string) (runModel, error) {
	var rm runModel
	if err := c.db.WithContext(ctx).First(&rm, "id = ?", runID).Error; err != nil {
		return rm, keyed(404, PipeNotFound, map[string]any{"runId": runID})
	}
	return rm, nil
}
