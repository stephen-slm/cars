package repository

import (
	"time"
)

type Execution struct {
	ID string `gorm:"primarykey"`

	Language   string
	Status     string
	TestStatus string

	CompileMs       int64
	RuntimeMs       int64
	RuntimeMemoryMb float64

	CreatedAt time.Time
	UpdatedAt time.Time
}

func (c Client) InsertExecution(execution *Execution) error {
	result := c.DB.Create(execution)
	return result.Error
}

func (c Client) UpdateExecution(id string, columns *Execution) (bool, error) {
	result := c.DB.Model(&Execution{}).Where("id = ?", id).Select(
		"Status", "TestStatus", "CompileMs", "RuntimeMs", "RuntimeMemoryMb",
	).Updates(columns)
	return result.RowsAffected > 0, result.Error
}

func (c Client) GetExecution(id string) (Execution, error) {
	execution := Execution{}

	result := c.DB.Where("id = ?", id).First(&execution)
	return execution, result.Error
}

func (c Client) UpdateExecutionStatus(id string, status string) error {
	result := c.DB.Model(&Execution{}).Where("id = ?", id).Update("status", status)
	return result.Error
}
