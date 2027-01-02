{
  "after delete": [
    {
      "ApplyOnTransformedLogs": false,
      "CreationTime": null,
      "EmitSystemFieldDimensions": null,
      "FieldSelectionCriteria": null,
      "FilterName": "b-filter",
      "FilterPattern": "WARN",
      "LogGroupName": "test-metric-filters-lifecycle",
      "MetricTransformations": [
        {
          "MetricName": "warnings",
          "MetricNamespace": "filters-lifecycle",
          "MetricValue": "1",
          "DefaultValue": null,
          "Dimensions": null,
          "Unit": "None"
        }
      ]
    }
  ],
  "by metric": [
    {
      "ApplyOnTransformedLogs": false,
      "CreationTime": null,
      "EmitSystemFieldDimensions": null,
      "FieldSelectionCriteria": null,
      "FilterName": "b-filter",
      "FilterPattern": "WARN",
      "LogGroupName": "test-metric-filters-lifecycle",
      "MetricTransformations": [
        {
          "MetricName": "warnings",
          "MetricNamespace": "filters-lifecycle",
          "MetricValue": "1",
          "DefaultValue": null,
          "Dimensions": null,
          "Unit": "None"
        }
      ]
    }
  ],
  "first page": [
    {
      "ApplyOnTransformedLogs": false,
      "CreationTime": null,
      "EmitSystemFieldDimensions": null,
      "FieldSelectionCriteria": null,
      "FilterName": "a-filter",
      "FilterPattern": "FATAL",
      "LogGroupName": "test-metric-filters-lifecycle",
      "MetricTransformations": [
        {
          "MetricName": "fatals",
          "MetricNamespace": "filters-lifecycle",
          "MetricValue": "1",
          "DefaultValue": null,
          "Dimensions": null,
          "Unit": "None"
        }
      ]
    }
  ],
  "second page": [
    {
      "ApplyOnTransformedLogs": false,
      "CreationTime": null,
      "EmitSystemFieldDimensions": null,
      "FieldSelectionCriteria": null,
      "FilterName": "b-filter",
      "FilterPattern": "WARN",
      "LogGroupName": "test-metric-filters-lifecycle",
      "MetricTransformations": [
        {
          "MetricName": "warnings",
          "MetricNamespace": "filters-lifecycle",
          "MetricValue": "1",
          "DefaultValue": null,
          "Dimensions": null,
          "Unit": "None"
        }
      ]
    }
  ]
}