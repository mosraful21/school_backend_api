package models

type Notice struct {
	ID            int64   `json:"id"`
	Title         string  `json:"title"`
	Content       *string `json:"content"`
	File          *string `json:"file"`
	Type          int     `json:"type"`
	CreatedBy     *int64  `json:"created_by"`
	Status        int     `json:"status"`
	CreatedAt     int64   `json:"created_at"`
	UpdatedAt     int64   `json:"updated_at"`
	CreatedByName *string `json:"created_by_name"`
}

type NoticeCreateRequest struct {
	Title   string  `json:"title" validate:"required,min=2,max=200"`
	Content *string `json:"content" validate:"omitempty,max=65535"`
	File    *string `json:"file" validate:"omitempty,max=255"`
	Type    *int    `json:"type" validate:"omitempty,oneof=1 2 3"`
	Status  *int    `json:"status" validate:"omitempty,oneof=1 2 3"`
}

type NoticeUpdateRequest struct {
	Title   *string `json:"title" validate:"omitempty,min=2,max=200"`
	Content *string `json:"content" validate:"omitempty,max=65535"`
	File    *string `json:"file" validate:"omitempty,max=255"`
	Type    *int    `json:"type" validate:"omitempty,oneof=1 2 3"`
}
