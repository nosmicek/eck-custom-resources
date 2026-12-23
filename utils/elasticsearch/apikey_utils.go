package elasticsearch

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"strings"

	"github.com/elastic/go-elasticsearch/v9"
	"github.com/xco-sk/eck-custom-resources/apis/es.eck/v1alpha1"
	"github.com/xco-sk/eck-custom-resources/utils"
	k8sv1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// invalidateApikeyRequest is the body of the invalidate call. Elasticsearch rejects
// unknown fields, so the body the key was created with cannot be sent instead.
type invalidateApikeyRequest struct {
	Ids   []string `json:"ids,omitempty"`
	Name  string   `json:"name,omitempty"`
	Owner bool     `json:"owner,omitempty"`
}

func DeleteApikey(cli client.Client, ctx context.Context, esClient *elasticsearch.Client, apikey v1alpha1.ElasticsearchApikey, req ctrl.Request) (ctrl.Result, error) {
	request, err := newInvalidateApikeyRequest(cli, ctx, apikey, req)
	if err != nil {
		return utils.GetRequeueResult(), err
	}

	if request != nil {
		if result, err := invalidateApikey(esClient, *request); err != nil {
			return result, err
		}
	}

	if err := DeleteApikeySecret(cli, ctx, req.Namespace, req.Name); err != nil {
		return utils.GetRequeueResult(), err
	}

	return ctrl.Result{}, nil
}

// newInvalidateApikeyRequest selects the key by the id held in the generated secret.
// Names are not unique in Elasticsearch, so the name is used only when the id is not
// available, and then only for keys owned by the operator's own user. It returns nil
// when there is neither: Elasticsearch requires a name, so no key was ever created.
func newInvalidateApikeyRequest(cli client.Client, ctx context.Context, apikey v1alpha1.ElasticsearchApikey, req ctrl.Request) (*invalidateApikeyRequest, error) {
	var secret k8sv1.Secret
	if err := cli.Get(ctx, client.ObjectKey{Namespace: req.Namespace, Name: req.Name}, &secret); client.IgnoreNotFound(err) != nil {
		return nil, err
	}

	if id, ok := apikeyId(secret.Data["apikey"]); ok {
		return &invalidateApikeyRequest{Ids: []string{id}}, nil
	}

	var body struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(apikey.Spec.Body), &body); err != nil || body.Name == "" {
		return nil, nil
	}
	return &invalidateApikeyRequest{Name: body.Name, Owner: true}, nil
}

// apikeyId extracts the id from an encoded API key, which is base64 of "id:api_key".
func apikeyId(encoded []byte) (string, bool) {
	decoded, err := base64.StdEncoding.DecodeString(string(encoded))
	if err != nil {
		return "", false
	}
	id, _, found := strings.Cut(string(decoded), ":")
	return id, found && id != ""
}

func invalidateApikey(esClient *elasticsearch.Client, request invalidateApikeyRequest) (ctrl.Result, error) {
	requestBody, err := json.Marshal(request)
	if err != nil {
		return utils.GetRequeueResult(), err
	}

	res, err := esClient.Security.InvalidateAPIKey(bytes.NewReader(requestBody))
	if err != nil || res.IsError() {
		return HandleDeleteResponse(err, res)
	}
	defer res.Body.Close()

	// Keys that could not be invalidated are reported in a 200 response.
	var response struct {
		ErrorCount   int             `json:"error_count"`
		ErrorDetails json.RawMessage `json:"error_details"`
	}
	if err := json.NewDecoder(res.Body).Decode(&response); err != nil {
		return utils.GetRequeueResult(), err
	}
	if response.ErrorCount > 0 {
		return utils.GetRequeueResult(), fmt.Errorf("failed to invalidate %d API key(s): %s", response.ErrorCount, response.ErrorDetails)
	}
	return ctrl.Result{}, nil
}

func CreateApikey(cli client.Client, ctx context.Context, esClient *elasticsearch.Client, apikey v1alpha1.ElasticsearchApikey, req ctrl.Request) (ctrl.Result, error) {
	response, err := esClient.Security.CreateAPIKey(strings.NewReader(apikey.Spec.Body))

	if err != nil || response.IsError() {
		return utils.GetRequeueResult(), GetClientErrorOrResponseError(err, response)
	}

	defer response.Body.Close()
	body, err := ioutil.ReadAll(response.Body)
	if err != nil {
		return utils.GetRequeueResult(), err
	}

	var responseMap map[string]interface{}
	errs := json.Unmarshal([]byte(body), &responseMap)
	if err != nil {
		return utils.GetRequeueResult(), errs
	}

	apikeyEncoded, ok := responseMap["encoded"].(string)
	if !ok {
		fmt.Println("ApikeyEncoded's value conversion failed")
	}

	data := map[string][]byte{
		"apikey": []byte(apikeyEncoded),
	}

	if err := CreateApikeySecret(cli, ctx, req.Namespace, req.Name, data); err != nil {
		return utils.GetRequeueResult(), err
	}

	return ctrl.Result{}, nil
}

func CreateApikeySecret(cli client.Client, ctx context.Context, namespace string, secretName string, data map[string][]byte) error {
	newSecret := &k8sv1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: namespace,
			Name:      secretName,
		},
		Data: data,
		Type: k8sv1.SecretTypeOpaque,
	}

	if err := cli.Create(ctx, newSecret); err != nil {
		return err
	}
	return nil
}

func DeleteApikeySecret(cli client.Client, ctx context.Context, namespace string, secretName string) error {
	secret := &k8sv1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Namespace: namespace,
			Name:      secretName,
		},
	}
	return client.IgnoreNotFound(cli.Delete(ctx, secret))
}
