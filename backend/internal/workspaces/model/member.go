package model

type AddMemberRequest struct {
	Email string `json:"email"`
	Role  string `json:"role"`
}
type MemberResponse struct {
	UserID int64  `json:"user_id"`
	Email  string `json:"email"`
	Role   string `json:"role"`
}
