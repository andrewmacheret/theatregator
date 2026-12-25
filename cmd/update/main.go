// Command update refreshes the list of shows. It runs once a day on AWS Lambda, or by hand:
//
//	go run ./cmd/update                     # reads the live sites, writes to ./out, no AI
//	go run ./cmd/update -ai 2               # may also make up to 2 Gemini calls today
//	go run ./cmd/update -pages .cache/day2  # reads saved pages instead
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"github.com/andrewmacheret/seattle-shows/internal/dates"
	"github.com/andrewmacheret/seattle-shows/internal/fetch"
	"github.com/andrewmacheret/seattle-shows/internal/gemini"
	"github.com/andrewmacheret/seattle-shows/internal/job"
	"github.com/andrewmacheret/seattle-shows/internal/store"
)

const (
	aiCalls = 10 // a day, on Gemini's free tier
	delay   = 2 * time.Second
)

func now() time.Time { return time.Now().In(dates.Seattle) }

func main() {
	log.SetFlags(0)
	if os.Getenv("AWS_LAMBDA_FUNCTION_NAME") != "" {
		lambda.Start(onLambda)
		return
	}
	if err := locally(); err != nil {
		log.Fatal(err)
	}
}

func locally() error {
	out := flag.String("out", "out", "where to write the list and the state")
	pages := flag.String("pages", "", "read only the pages saved in this folder")
	calls := flag.Int("ai", 0, "the most Gemini calls to make today")
	noPosters := flag.Bool("no-posters", false, "skip the pictures")
	at := flag.String("at", "", `pretend it's this time, like "2026-12-24T12:00"`)
	flag.Parse()

	c := fetch.New(*pages, delay)
	c.Offline = *pages != ""
	private := store.Folder(filepath.Join(*out, "private"))
	j := &job.Job{
		Fetch: c.Get, State: private, Public: store.Folder(filepath.Join(*out, "data")),
		NoPosters: *noPosters, Now: now, Log: log.Printf,
		Mail: func(subject, body string) error {
			log.Printf("--- email: %s\n%s---", subject, body)
			return nil
		},
	}
	if *at != "" {
		t, err := time.ParseInLocation("2006-01-02T15:04", *at, dates.Seattle)
		if err != nil {
			return err
		}
		began := time.Now()
		j.Now = func() time.Time { return t.Add(time.Since(began)) }
	}
	if *calls > 0 {
		key, err := os.ReadFile(".gemini")
		if err != nil {
			return err
		}
		j.AI = &gemini.Client{Key: strings.TrimSpace(string(key)), Limit: *calls, Store: private, Now: now, Log: log.Printf}
	}
	return j.Run()
}

func onLambda(ctx context.Context) error {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return err
	}
	mail := func(subject, body string) error {
		_, err := sesv2.NewFromConfig(cfg).SendEmail(ctx, &sesv2.SendEmailInput{
			FromEmailAddress: aws.String(os.Getenv("EMAIL_FROM")),
			Destination:      &types.Destination{ToAddresses: []string{os.Getenv("EMAIL_TO")}},
			Content: &types.EmailContent{Simple: &types.Message{
				Subject: &types.Content{Data: &subject},
				Body:    &types.Body{Text: &types.Content{Data: &body}},
			}},
		})
		return err
	}
	if err = run(ctx, cfg, mail); err != nil {
		err = errors.Join(err, mail("Seattle Shows: the daily update failed", fmt.Sprintf("%v\n\nLog: %s\n", err, os.Getenv("AWS_LAMBDA_LOG_GROUP_NAME"))))
	}
	return err
}

func run(ctx context.Context, cfg aws.Config, mail func(string, string) error) error {
	key, err := ssm.NewFromConfig(cfg).GetParameter(ctx, &ssm.GetParameterInput{
		Name: aws.String(os.Getenv("GEMINI_KEY_PARAMETER")), WithDecryption: aws.Bool(true),
	})
	if err != nil {
		return err
	}
	files := s3.NewFromConfig(cfg)
	private := store.Bucket{Client: files, Name: os.Getenv("STATE_BUCKET")}
	j := &job.Job{
		Fetch: fetch.New("", delay).Get, State: private,
		Public: store.Bucket{Client: files, Name: os.Getenv("SITE_BUCKET"), Prefix: os.Getenv("SITE_PREFIX")},
		AI:     &gemini.Client{Key: strings.TrimSpace(*key.Parameter.Value), Limit: aiCalls, Store: private, Now: now, Log: log.Printf},
		Now:    now, Mail: mail, Log: log.Printf, StopAI: 10 * time.Minute,
	}
	return j.Run()
}
