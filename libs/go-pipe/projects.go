package gopipe

import (
	"context"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
)

// Project is a durable grouping of pipes in the control plane. It holds no data
// plane state and never appears in the audit ledger as a data source.
type Project struct {
	ID          string `gorm:"primaryKey"`
	Name        string `gorm:"uniqueIndex"`
	Description string
	Color       string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (Project) TableName() string { return "pipe_projects" }

// ProjectInfo is the public view of a project, including its pipe count.
type ProjectInfo struct {
	ID          string
	Name        string
	Description string
	Color       string
	PipeCount   int
}

type projectStore struct {
	db *gorm.DB
}

func newProjectStore(db *gorm.DB) *projectStore { return &projectStore{db: db} }

func projectNotFound(id string) error {
	return keyed(http.StatusNotFound, PipeNotFound, map[string]any{"projectId": id})
}

func (s *projectStore) create(ctx context.Context, name, description, color string) (*Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "project name required"})
	}
	now := time.Now().UTC()
	p := Project{ID: newID(), Name: name, Description: description, Color: color, CreatedAt: now, UpdatedAt: now}
	if err := s.db.WithContext(ctx).Create(&p).Error; err != nil {
		return nil, keyed(http.StatusConflict, PipeSinkConflict, map[string]any{"reason": "project name already exists"})
	}
	return &p, nil
}

func (s *projectStore) get(ctx context.Context, id string) (*Project, error) {
	var p Project
	if err := s.db.WithContext(ctx).First(&p, "id = ?", id).Error; err != nil {
		return nil, projectNotFound(id)
	}
	return &p, nil
}

func (s *projectStore) list(ctx context.Context) ([]ProjectInfo, error) {
	type row struct {
		ID          string
		Name        string
		Description string
		Color       string
		PipeCount   int64
	}
	var rows []row
	err := s.db.WithContext(ctx).
		Model(&Project{}).
		Select("pipe_projects.id, pipe_projects.name, pipe_projects.description, pipe_projects.color, COUNT(pipe_definitions.id) AS pipe_count").
		Joins("LEFT JOIN pipe_definitions ON pipe_definitions.project_id = pipe_projects.id").
		Group("pipe_projects.id, pipe_projects.name, pipe_projects.description, pipe_projects.color").
		Order("pipe_projects.name asc").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]ProjectInfo, len(rows))
	for i, r := range rows {
		out[i] = ProjectInfo{
			ID: r.ID, Name: r.Name, Description: r.Description, Color: r.Color, PipeCount: int(r.PipeCount),
		}
	}
	return out, nil
}

func (s *projectStore) update(ctx context.Context, id, name, description, color string) (*Project, error) {
	p, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, keyed(http.StatusBadRequest, PipeConfigInvalid, map[string]any{"reason": "project name required"})
	}
	p.Name = name
	p.Description = description
	p.Color = color
	p.UpdatedAt = time.Now().UTC()
	if err := s.db.WithContext(ctx).Save(p).Error; err != nil {
		return nil, keyed(http.StatusConflict, PipeSinkConflict, map[string]any{"reason": "project name already exists"})
	}
	return p, nil
}

// delete removes the project and unassigns its pipes — pipes are never deleted.
func (s *projectStore) delete(ctx context.Context, id string) error {
	if _, err := s.get(ctx, id); err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&pipeModel{}).Where("project_id = ?", id).Update("project_id", "").Error; err != nil {
			return err
		}
		return tx.Delete(&Project{}, "id = ?", id).Error
	})
}

func (s *projectStore) assign(ctx context.Context, pipeID, projectID string) error {
	if _, err := (&controlStore{db: s.db}).getPipeModel(ctx, pipeID); err != nil {
		return err
	}
	if projectID != "" {
		if _, err := s.get(ctx, projectID); err != nil {
			return err
		}
	}
	return s.db.WithContext(ctx).Model(&pipeModel{}).Where("id = ?", pipeID).Update("project_id", projectID).Error
}
