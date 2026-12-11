package desk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

type Objects struct {
	client *s3.Client
	bucket string
}

func NewObjects(ctx context.Context) (*Objects, error) {
	region := os.Getenv("AWS_REGION")
	if region == "" {
		region = "us-east-1"
	}
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region), config.WithRetryMaxAttempts(2))
	if err != nil {
		return nil, err
	}
	endpoint := os.Getenv("DESK_S3_ENDPOINT")
	bucket := os.Getenv("DESK_S3_BUCKET")
	if bucket == "" {
		return nil, errors.New("DESK_S3_BUCKET is required")
	}
	client := s3.NewFromConfig(cfg, func(options *s3.Options) {
		if endpoint != "" {
			options.BaseEndpoint = aws.String(endpoint)
			options.UsePathStyle = true
		}
		options.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
	})
	return &Objects{client, bucket}, nil
}

func (o *Objects) Ping(ctx context.Context) error {
	_, err := o.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(o.bucket)})
	return err
}

func (o *Objects) Ensure(ctx context.Context) error {
	var last error
	for attempt := 0; attempt < 15; attempt++ {
		perRequest, done := context.WithTimeout(ctx, 3*time.Second)
		last = o.Ping(perRequest)
		if last != nil {
			var api smithy.APIError
			if errors.As(last, &api) && (api.ErrorCode() == "NotFound" || api.ErrorCode() == "NoSuchBucket" || api.ErrorCode() == "404") {
				input := &s3.CreateBucketInput{Bucket: aws.String(o.bucket)}
				if os.Getenv("DESK_S3_ENDPOINT") == "" && o.client.Options().Region != "us-east-1" {
					input.CreateBucketConfiguration = &types.CreateBucketConfiguration{
						LocationConstraint: types.BucketLocationConstraint(o.client.Options().Region),
					}
				}
				_, last = o.client.CreateBucket(perRequest, input)
			}
		}
		done()
		if last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return fmt.Errorf("initialize private bucket: %w", last)
}

func (o *Objects) Put(ctx context.Context, key, kind string, body []byte) error {
	_, err := o.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(o.bucket), Key: aws.String(key), ContentType: aws.String(kind),
		Body: bytes.NewReader(body), ContentLength: aws.Int64(int64(len(body))),
	})
	return err
}

func (o *Objects) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	result, err := o.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(o.bucket), Key: aws.String(key)})
	if err != nil {
		return nil, err
	}
	return result.Body, nil
}

func (o *Objects) Delete(ctx context.Context, key string) error {
	_, err := o.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(o.bucket), Key: aws.String(key)})
	return err
}

func objectKey(appID, id string) string {
	return strings.Join([]string{"applications", appID, id}, "/")
}
