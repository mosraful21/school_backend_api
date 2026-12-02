package models

type File struct {
	ID        int64   `json:"id"`
	ParentID  *int64  `json:"parentId"`
	Name      string  `json:"name"`
	Type      string  `json:"type"`
	FileType  *string `json:"fileType"`
	Size      int64   `json:"size"`
	Path      *string `json:"path"`
	CreatedAt int64   `json:"created_at"`
	UpdatedAt int64   `json:"updated_at"`
}

type FileFolderRequest struct {
	Name     string `json:"name"`
	ParentID *int64 `json:"parentId"`
}

type FileRenameRequest struct {
	Name string `json:"name"`
}

type FileMoveRequest struct {
	ParentID *int64 `json:"parentId"`
}
