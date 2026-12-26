package config

import (
	"os"
	"path/filepath"

	"wa-bot/internal/platform/objectstorage"
)

// ObjectStorageConfigFromEnv reads the object storage provider settings:
//
//	OBJECT_STORAGE_DRIVER                sqlite (default) | s3
//	OBJECT_STORAGE_BUCKET                logical bucket, default wa-bot
//	OBJECT_STORAGE_SQLITE_PATH           default accounts/{account}/database/objectstorage.sqlite
//	OBJECT_STORAGE_PENDING_SQLITE_PATH   default tmp/pending-objectstorage.sqlite
//	S3_ENDPOINT, S3_REGION, S3_ACCESS_KEY_ID, S3_SECRET_ACCESS_KEY,
//	S3_BUCKET (remote bucket, default = OBJECT_STORAGE_BUCKET), S3_FORCE_PATH_STYLE
func ObjectStorageConfigFromEnv() objectstorage.Config {
	bucket := EnvOr("OBJECT_STORAGE_BUCKET", objectstorage.DefaultBucket)
	return objectstorage.Config{
		Driver:            EnvOr("OBJECT_STORAGE_DRIVER", "sqlite"),
		Bucket:            bucket,
		SQLitePath:        EnvOr("OBJECT_STORAGE_SQLITE_PATH", filepath.Join(AccountsRoot, objectstorage.AccountPlaceholder, "database", "objectstorage.sqlite")),
		PendingSQLitePath: EnvOr("OBJECT_STORAGE_PENDING_SQLITE_PATH", filepath.Join("tmp", "pending-objectstorage.sqlite")),
		S3: objectstorage.S3Config{
			Endpoint:        os.Getenv("S3_ENDPOINT"),
			Region:          EnvOr("S3_REGION", "us-east-1"),
			AccessKeyID:     os.Getenv("S3_ACCESS_KEY_ID"),
			SecretAccessKey: os.Getenv("S3_SECRET_ACCESS_KEY"),
			ForcePathStyle:  EnvBool("S3_FORCE_PATH_STYLE"),
			RemoteBucket:    EnvOr("S3_BUCKET", bucket),
		},
	}
}
