package model

import "time"

type Post struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	AuthorID  uint      `gorm:"index" json:"authorId"`
	Author    *User     `gorm:"foreignKey:AuthorID" json:"author,omitempty"`
	Status    string    `json:"status,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

type CreatePostDTO struct {
	Title    string `json:"title" validate:"required" example:"Hello world"`
	Content  string `json:"content" example:"This is my first post."`
	AuthorID uint   `json:"authorId,omitempty" example:"1"`
	Status   string `json:"status,omitempty" example:"draft"`
}

type UpdatePostDTO struct {
	Title   string `json:"title,omitempty" example:"An updated title"`
	Content string `json:"content,omitempty" example:"Updated post body."`
	Status  string `json:"status,omitempty" example:"pending"`
}
